package parser

import (
	"bytes"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// k8sPricedKinds are the only Kubernetes workload kinds priced by this
// parser — both have a real, declared "replicas" count. DaemonSet's real
// pod count depends on live cluster node count (unknowable from a static
// manifest); Job/CronJob have no steady "replicas" concept at all. Every
// other kind (Service, ConfigMap, Ingress, ...) genuinely has no separate
// compute cost of its own, same as a VPC or security group — skipped
// entirely, not shown at $0.
var k8sPricedKinds = map[string]bool{
	"deployment":  true,
	"statefulset": true,
}

// k8sManifestDoc is the subset of a rendered Kubernetes manifest document
// (one `helm template`/`kustomize build` output object) this tool reads —
// just enough to price a Deployment/StatefulSet's real declared pod
// compute request, nothing workload-behavior-specific (probes, volumes,
// env vars, ... are all irrelevant to cost).
type k8sManifestDoc struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name      string            `yaml:"name"`
		Namespace string            `yaml:"namespace"`
		Labels    map[string]string `yaml:"labels"`
	} `yaml:"metadata"`
	Spec struct {
		Replicas *int `yaml:"replicas"`
		Template struct {
			Spec struct {
				Containers []k8sContainer `yaml:"containers"`
			} `yaml:"spec"`
		} `yaml:"template"`
	} `yaml:"spec"`
}

type k8sContainer struct {
	Resources struct {
		Requests struct {
			CPU    string `yaml:"cpu"`
			Memory string `yaml:"memory"`
		} `yaml:"requests"`
	} `yaml:"resources"`
}

// LooksLikeKubernetesManifest reports whether any of data's `---`-delimited
// YAML documents has both apiVersion and kind set — the same
// unambiguous-marker-field detection style LooksLikeAtmosRoot uses for
// atmos.yaml, just content-based instead of filename-based since this is a
// file format, not a directory root (see loadKubernetesInfrastructure's doc
// comment for why no external helm/kustomize binary invocation is needed
// here). This tool's own YAML/JSON schema has no apiVersion/kind top-level
// keys at all, so there's no collision risk with native-format detection.
//
// Every document is checked, not just the first: `helm template` output
// routinely leads with a comment-only or otherwise marker-less document
// (a bare `# Source: chart/templates/x.yaml` line, an empty doc between
// separators), and bailing on the first one misclassified the whole file
// as non-Kubernetes even when documents 2..N were perfectly good workloads.
func LooksLikeKubernetesManifest(data []byte) bool {
	for _, doc := range splitYAMLDocuments(data) {
		var probe struct {
			APIVersion string `yaml:"apiVersion"`
			Kind       string `yaml:"kind"`
		}
		if err := yaml.Unmarshal(doc, &probe); err != nil {
			continue
		}
		if probe.APIVersion != "" && probe.Kind != "" {
			return true
		}
	}
	return false
}

// splitYAMLDocuments splits a multi-document YAML stream on its `---`
// document separators, trimming whitespace and dropping empty documents
// (a leading/trailing separator, or a comment-only document, is common in
// real helm template/kustomize build output). A leading separator at the
// very start of data (no preceding newline) is handled by prepending a
// newline before splitting.
func splitYAMLDocuments(data []byte) [][]byte {
	var docs [][]byte
	for _, raw := range bytes.Split(append([]byte("\n"), data...), []byte("\n---")) {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 {
			continue
		}
		docs = append(docs, trimmed)
	}
	return docs
}

// loadKubernetesInfrastructure converts an already-rendered Kubernetes
// manifest (the output of `helm template`/`kustomize build`, saved to a
// file or piped in — the user renders it, this tool never shells out to
// helm/kustomize itself, the same trust boundary CDK input already
// establishes: "run cdk synth yourself, point this tool at the result")
// into model.Infrastructure. Only Deployment/StatefulSet documents are
// priced (k8sPricedKinds); every other kind is parsed and skipped, not
// shown as an unpriced $0 line, since it was never a billable compute
// resource in the first place.
//
// Priced against AWS Fargate only (see pkg/cost's "k8s_workload" case) —
// pricing pods against EKS managed node group EC2 capacity would need a
// real bin-packing decision (which pods land on which node) this tool has
// no way to reproduce without guessing, the same reasoning that already
// keeps aws_autoscaling_group's mixed_instances_policy unresolved from
// static config alone. Deliberately out of scope, not deferred-but-planned.
func loadKubernetesInfrastructure(data []byte) (model.Infrastructure, error) {
	type namespaceGroup struct {
		namespace string
		resources []model.Resource
	}
	groups := map[string]*namespaceGroup{}
	var order []string

	for _, doc := range splitYAMLDocuments(data) {
		var manifest k8sManifestDoc
		if err := yaml.Unmarshal(doc, &manifest); err != nil {
			return model.Infrastructure{}, i18n.Errorf("parse kubernetes manifest: %w", err)
		}
		if !k8sPricedKinds[strings.ToLower(manifest.Kind)] {
			continue
		}
		if strings.TrimSpace(manifest.Metadata.Name) == "" {
			continue
		}

		namespace := strings.TrimSpace(manifest.Metadata.Namespace)
		if namespace == "" {
			namespace = "default"
		}
		g, ok := groups[namespace]
		if !ok {
			g = &namespaceGroup{namespace: namespace}
			groups[namespace] = g
			order = append(order, namespace)
		}
		g.resources = append(g.resources, convertK8sWorkload(manifest))
	}

	if len(order) == 0 {
		return model.Infrastructure{}, i18n.Errorf("kubernetes manifest contains no supported workload (Deployment/StatefulSet)")
	}

	var resources []model.Resource
	for _, namespace := range order {
		resources = append(resources, setStackPath(groups[namespace].resources, namespace)...)
	}

	infra := model.Infrastructure{
		Name:      "kubernetes",
		Provider:  "aws",
		Resources: resources,
	}
	return finalizeInfrastructure(infra)
}

// convertK8sWorkload sums every container's declared resources.requests
// (init containers excluded — a documented simplification, see
// model.Resource.PodVCPU's doc comment) into one priced model.Resource,
// Count set to the workload's real declared replicas (Kubernetes' own
// default of 1 when the field is omitted).
func convertK8sWorkload(m k8sManifestDoc) model.Resource {
	var totalCPU, totalMemGB float64
	for _, c := range m.Spec.Template.Spec.Containers {
		totalCPU += parseK8sCPU(c.Resources.Requests.CPU)
		totalMemGB += parseK8sMemory(c.Resources.Requests.Memory)
	}

	// Replicas is a *int so "field omitted" (nil, Kubernetes' own default of
	// 1) can be told apart from an explicit `replicas: 0` (a real, valid
	// state -- paused via `kubectl scale --replicas=0`, or a maintenance-
	// mode manifest) -- without DesiredZero below, an explicit 0 was
	// previously indistinguishable from "omitted" and priced as if 1
	// replica were running.
	replicas := 1
	if m.Spec.Replicas != nil {
		replicas = *m.Spec.Replicas
	}

	return model.Resource{
		Type:        "k8s_workload",
		Name:        m.Metadata.Name,
		Address:     strings.ToLower(m.Kind) + "/" + m.Metadata.Name,
		Count:       replicas,
		DesiredZero: m.Spec.Replicas != nil && *m.Spec.Replicas == 0,
		PodVCPU:     totalCPU,
		PodMemoryGB: totalMemGB,
		Tags:        m.Metadata.Labels,
	}
}

// parseK8sCPU parses a Kubernetes CPU quantity ("500m" = 0.5 cores, "1"/
// "2.5" = whole/fractional cores) into vCPU cores. Unrecognized/malformed
// input returns 0 (priced as an empty request, same "missing data isn't a
// guess" posture snapToValidFargateSize's own floor already applies).
func parseK8sCPU(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if strings.HasSuffix(s, "m") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "m"), 64)
		if err != nil {
			return 0
		}
		return v / 1000
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}

// k8sMemorySuffixes maps every Kubernetes memory quantity suffix this
// parser recognizes to its value in bytes — binary (Ki/Mi/Gi/Ti, powers of
// 1024) and decimal (k/M/G/T, powers of 1000) both real, distinct
// Kubernetes notations. Longer suffixes are checked first by
// parseK8sMemory (see its comment) so "Mi" is never mistaken for "M".
var k8sMemorySuffixes = []struct {
	suffix     string
	multiplier float64
}{
	{"Ki", 1024},
	{"Mi", 1024 * 1024},
	{"Gi", 1024 * 1024 * 1024},
	{"Ti", 1024 * 1024 * 1024 * 1024},
	{"k", 1000},
	{"K", 1000},
	{"M", 1000 * 1000},
	{"G", 1000 * 1000 * 1000},
	{"T", 1000 * 1000 * 1000 * 1000},
}

// parseK8sMemory parses a Kubernetes memory quantity into GB in the same
// sense AWS Fargate's task memory field actually uses (binary GiB,
// despite AWS's own "GB" label — confirmed against AWS's published
// Fargate size table, see fargate_sizes.go) — a Kubernetes "Gi"/"Mi"
// (already binary) maps 1:1; a decimal "G"/"M" is converted through bytes
// first, since 1 decimal GB is genuinely smaller than 1 binary GiB.
// strings.HasSuffix's exact-suffix matching means checking 2-character
// binary suffixes before 1-character decimal ones isn't actually required
// for correctness ("512Mi" never matches suffix "M", since it ends in
// "i") — k8sMemorySuffixes is still ordered binary-first for readability.
func parseK8sMemory(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	for _, sfx := range k8sMemorySuffixes {
		if !strings.HasSuffix(s, sfx.suffix) {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, sfx.suffix), 64)
		if err != nil {
			return 0
		}
		return (v * sfx.multiplier) / (1024 * 1024 * 1024)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v / (1024 * 1024 * 1024)
}
