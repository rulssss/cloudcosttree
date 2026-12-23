package parser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// testdata/dottedkeys holds one configuration planned four ways (real
// Terraform 1.15.6 plans): every parent block has two for_each instances of
// different sizes, and every child references one of them by literal key.
// "last" names the second instance, "first" the first, so a lookup that
// keeps "the last instance of the block" shows up; "dot" uses keys with a
// dot ("a.b", "c.d"), "undot" the same keys without one ("a_b", "c_d").

func loadDottedKeysFixture(t *testing.T, variant string) model.Infrastructure {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "dottedkeys", variant, "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	infra, err := buildTerraformInfrastructure(data)
	if err != nil {
		t.Fatalf("%s: %v", variant, err)
	}
	return infra
}

// dottedKeysSnapshot flattens the tree to address -> resource (children
// dropped), with the undotted keys spelled like the dotted ones.
func dottedKeysSnapshot(infra model.Infrastructure) map[string]string {
	out := map[string]string{}
	norm := strings.NewReplacer("a_b", "a.b", "c_d", "c.d", "a-b", "a.b", "c-d", "c.d")
	var walk func([]model.Resource, string)
	walk = func(rs []model.Resource, parent string) {
		for _, r := range rs {
			c := r
			c.Children = nil
			b, _ := json.Marshal(c)
			out[norm.Replace(r.Address)] = norm.Replace(string(b)) + " parent=" + norm.Replace(parent)
			walk(r.Children, r.Address)
		}
	}
	walk(infra.Resources, "")
	return out
}

// A key with a dot must resolve exactly like the same key without one.
func TestDottedForEachKeysResolveLikeUndotted(t *testing.T) {
	for _, which := range []string{"last", "first"} {
		dot := dottedKeysSnapshot(loadDottedKeysFixture(t, "dot-"+which))
		undot := dottedKeysSnapshot(loadDottedKeysFixture(t, "undot-"+which))
		if !reflect.DeepEqual(dot, undot) {
			for addr, d := range dot {
				if undot[addr] != d {
					t.Errorf("%s: %s\n  dotted:   %s\n  undotted: %s", which, addr, d, undot[addr])
				}
			}
			for addr := range undot {
				if _, ok := dot[addr]; !ok {
					t.Errorf("%s: %s only in the undotted plan", which, addr)
				}
			}
		}
	}
}

// Each child takes the values of the instance it names, never another
// instance of the same block.
func TestReferencesToOneInstanceResolveThatInstance(t *testing.T) {
	type want struct {
		consumerShards int
		asgType        string
		proxyClasses   []string // on the named proxy; the other has none
		vpnCount       int      // on the named endpoint
		cloudMap       int      // on the named registry
		wafApp         string
		clusterEngine  string
		clusterStorage string
	}
	cases := map[string]struct {
		named, other string
		w            want
	}{
		"undot-last":  {`["c_d"]`, `["a_b"]`, want{8, "m5.4xlarge", []string{"db.r5.4xlarge"}, 3, 5, `aws_amplify_app.site["c_d"]`, "aurora-postgresql", "aurora-iopt1"}},
		"undot-first": {`["a_b"]`, `["c_d"]`, want{2, "t3.micro", []string{"db.t3.micro"}, 3, 5, `aws_amplify_app.site["a_b"]`, "aurora-mysql", ""}},
		"dot-first":   {`["a.b"]`, `["c.d"]`, want{2, "t3.micro", []string{"db.t3.micro"}, 3, 5, `aws_amplify_app.site["a.b"]`, "aurora-mysql", ""}},
	}
	for variant, c := range cases {
		infra := loadDottedKeysFixture(t, variant)
		get := func(addr string) model.Resource {
			r, ok := findResourceByAddress(infra.Resources, addr)
			if !ok {
				t.Fatalf("%s: no %s", variant, addr)
			}
			return r
		}
		if got := get("aws_kinesis_stream_consumer.c").KinesisConsumerShardCount; got != c.w.consumerShards {
			t.Errorf("%s: consumer shards = %d, want %d", variant, got, c.w.consumerShards)
		}
		if r := get("aws_autoscaling_group.asg"); r.Type != "ec2" || r.InstanceType != c.w.asgType {
			t.Errorf("%s: ASG = %s %s, want ec2 %s", variant, r.Type, r.InstanceType, c.w.asgType)
		}
		if got := get("aws_db_proxy.px" + c.named).RDSProxyTargetInstanceClasses; !reflect.DeepEqual(got, c.w.proxyClasses) {
			t.Errorf("%s: proxy targets = %v, want %v", variant, got, c.w.proxyClasses)
		}
		if got := get("aws_db_proxy.px" + c.other).RDSProxyTargetInstanceClasses; len(got) != 0 {
			t.Errorf("%s: other proxy got targets %v", variant, got)
		}
		if got := get("aws_ec2_client_vpn_endpoint.vpn" + c.named).Count; got != c.w.vpnCount {
			t.Errorf("%s: endpoint associations = %d, want %d", variant, got, c.w.vpnCount)
		}
		if got := get("aws_ec2_client_vpn_endpoint.vpn" + c.other).Count; got > 1 {
			t.Errorf("%s: other endpoint count = %d, want the 1-hour default", variant, got)
		}
		if got := get("aws_service_discovery_service.sd" + c.named).CloudMapRegisteredInstances; got != c.w.cloudMap {
			t.Errorf("%s: registered instances = %d, want %d", variant, got, c.w.cloudMap)
		}
		if got := get("aws_service_discovery_service.sd" + c.other).CloudMapRegisteredInstances; got != 0 {
			t.Errorf("%s: other registry = %d, want 0", variant, got)
		}
		for _, app := range []string{"aws_amplify_app.site" + c.named, "aws_amplify_app.site" + c.other} {
			if got := get(app).AmplifyWAF; got != (app == c.w.wafApp) {
				t.Errorf("%s: %s AmplifyWAF = %v", variant, app, got)
			}
		}
		ci := get("aws_rds_cluster_instance.ci")
		if ci.Engine != c.w.clusterEngine || ci.ClusterStorageType != c.w.clusterStorage {
			t.Errorf("%s: cluster instance = %s/%q, want %s/%q", variant, ci.Engine, ci.ClusterStorageType, c.w.clusterEngine, c.w.clusterStorage)
		}
	}
}
