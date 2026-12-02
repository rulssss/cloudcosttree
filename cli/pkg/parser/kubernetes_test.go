package parser

import (
	"math"
	"testing"
)

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func TestParseK8sCPU(t *testing.T) {
	cases := []struct {
		in   string
		want float64
	}{
		{"500m", 0.5},
		{"250m", 0.25},
		{"1", 1},
		{"2.5", 2.5},
		{"", 0},
		{"not-a-number", 0},
	}
	for _, tc := range cases {
		if got := parseK8sCPU(tc.in); !almostEqual(got, tc.want) {
			t.Errorf("parseK8sCPU(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestParseK8sMemory(t *testing.T) {
	cases := []struct {
		in   string
		want float64
	}{
		{"512Mi", 0.5},
		{"1Gi", 1},
		{"2048Mi", 2},
		{"1G", 1000 * 1000 * 1000 / (1024 * 1024 * 1024.0)}, // decimal G is smaller than binary Gi
		{"1024Ki", 1024 * 1024 / (1024 * 1024 * 1024.0)},
		{"", 0},
		{"garbage", 0},
	}
	for _, tc := range cases {
		if got := parseK8sMemory(tc.in); !almostEqual(got, tc.want) {
			t.Errorf("parseK8sMemory(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestLooksLikeKubernetesManifest(t *testing.T) {
	cases := []struct {
		name string
		data string
		want bool
	}{
		{
			name: "real deployment manifest",
			data: "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\n",
			want: true,
		},
		{
			name: "leading separator",
			data: "---\napiVersion: v1\nkind: Service\nmetadata:\n  name: web\n",
			want: true,
		},
		{
			name: "this tool's own YAML schema",
			data: "name: my-infra\nprovider: aws\nregion: us-east-1\nresources:\n  - type: ec2\n    name: web\n    instance_type: t3.micro\n",
			want: false,
		},
		{
			name: "missing kind",
			data: "apiVersion: apps/v1\nmetadata:\n  name: web\n",
			want: false,
		},
		{
			name: "not yaml at all (json state file shape)",
			data: `{"terraform_version": "1.5.0", "resources": []}`,
			want: false,
		},
		{
			name: "helm template output: leading comment-only doc",
			data: "# Source: mychart/templates/serviceaccount.yaml\n---\napiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: web\n",
			want: true,
		},
		{
			name: "marker-less first doc, workload in a later doc",
			data: "foo: bar\nbaz: 1\n---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cfg\n---\napiVersion: apps/v1\nkind: StatefulSet\nmetadata:\n  name: db\n",
			want: true,
		},
		{
			name: "multi-doc, none are kubernetes objects",
			data: "# just a comment\n---\nfoo: bar\n---\nname: my-infra\nprovider: aws\n",
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := LooksLikeKubernetesManifest([]byte(tc.data)); got != tc.want {
				t.Errorf("LooksLikeKubernetesManifest(%q) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestLoadKubernetesInfrastructurePricesDeploymentAndStatefulSet(t *testing.T) {
	manifest := `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: prod
  labels:
    app.kubernetes.io/instance: my-release
spec:
  replicas: 3
  template:
    spec:
      containers:
        - name: app
          resources:
            requests:
              cpu: "500m"
              memory: "512Mi"
---
apiVersion: v1
kind: Service
metadata:
  name: web
  namespace: prod
spec:
  selector:
    app: web
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: db
  namespace: prod
spec:
  replicas: 1
  template:
    spec:
      containers:
        - name: db
          resources:
            requests:
              cpu: "1"
              memory: "2Gi"
`

	infra, err := loadKubernetesInfrastructure([]byte(manifest))
	if err != nil {
		t.Fatalf("loadKubernetesInfrastructure: %v", err)
	}

	if len(infra.Resources) != 2 {
		t.Fatalf("expected 2 priced resources (Service skipped), got %d: %+v", len(infra.Resources), infra.Resources)
	}

	byName := map[string]int{}
	for i, r := range infra.Resources {
		byName[r.Name] = i
		if r.Type != "k8s_workload" {
			t.Errorf("resource %q Type = %q, want k8s_workload", r.Name, r.Type)
		}
		if r.StackPath != "prod" {
			t.Errorf("resource %q StackPath = %q, want %q", r.Name, r.StackPath, "prod")
		}
	}

	web := infra.Resources[byName["web"]]
	if web.Count != 3 {
		t.Errorf("web Count = %d, want 3", web.Count)
	}
	if !almostEqual(web.PodVCPU, 0.5) {
		t.Errorf("web PodVCPU = %v, want 0.5", web.PodVCPU)
	}
	if !almostEqual(web.PodMemoryGB, 0.5) {
		t.Errorf("web PodMemoryGB = %v, want 0.5", web.PodMemoryGB)
	}
	if web.Tags["app.kubernetes.io/instance"] != "my-release" {
		t.Errorf("web Tags = %+v, want app.kubernetes.io/instance=my-release", web.Tags)
	}

	db := infra.Resources[byName["db"]]
	if db.Count != 1 {
		t.Errorf("db Count = %d, want 1", db.Count)
	}
	if !almostEqual(db.PodVCPU, 1) {
		t.Errorf("db PodVCPU = %v, want 1", db.PodVCPU)
	}
	if !almostEqual(db.PodMemoryGB, 2) {
		t.Errorf("db PodMemoryGB = %v, want 2", db.PodMemoryGB)
	}
}

func TestLoadKubernetesInfrastructureSumsMultipleContainers(t *testing.T) {
	manifest := `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: multi
spec:
  template:
    spec:
      containers:
        - name: app
          resources:
            requests:
              cpu: "250m"
              memory: "256Mi"
        - name: sidecar
          resources:
            requests:
              cpu: "250m"
              memory: "256Mi"
`
	infra, err := loadKubernetesInfrastructure([]byte(manifest))
	if err != nil {
		t.Fatalf("loadKubernetesInfrastructure: %v", err)
	}
	if len(infra.Resources) != 1 {
		t.Fatalf("expected 1 resource, got %d", len(infra.Resources))
	}
	r := infra.Resources[0]
	if !almostEqual(r.PodVCPU, 0.5) {
		t.Errorf("PodVCPU = %v, want 0.5 (summed across 2 containers)", r.PodVCPU)
	}
	if !almostEqual(r.PodMemoryGB, 0.5) {
		t.Errorf("PodMemoryGB = %v, want 0.5 (summed across 2 containers)", r.PodMemoryGB)
	}
	if r.StackPath != "default" {
		t.Errorf("StackPath = %q, want %q (no namespace declared)", r.StackPath, "default")
	}
	if r.Count != 1 {
		t.Errorf("Count = %d, want 1 (no replicas declared, Kubernetes default)", r.Count)
	}
}

func TestLoadKubernetesInfrastructureNoPricedWorkloadsErrors(t *testing.T) {
	manifest := `
apiVersion: v1
kind: ConfigMap
metadata:
  name: cfg
data:
  key: value
`
	if _, err := loadKubernetesInfrastructure([]byte(manifest)); err == nil {
		t.Error("expected an error when the manifest has no priced Deployment/StatefulSet, got nil")
	}
}
