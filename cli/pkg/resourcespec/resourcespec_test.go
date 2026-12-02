package resourcespec

import "testing"

func TestTypesFor_KnownFlag(t *testing.T) {
	got := TypesFor("iops")
	want := []string{"rds", "rds_cluster", "ebs", "ec2"}
	if len(got) != len(want) {
		t.Fatalf("TypesFor(iops) = %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i] != w {
			t.Fatalf("TypesFor(iops)[%d] = %q, want %q", i, got[i], w)
		}
	}
}

func TestTypesFor_UnknownFlagReturnsNil(t *testing.T) {
	if got := TypesFor("hours-per-month"); got != nil {
		t.Fatalf("TypesFor(hours-per-month) = %v, want nil (unrestricted, no entry)", got)
	}
}

func TestHasType(t *testing.T) {
	cases := []struct {
		flag, resourceType string
		want               bool
	}{
		{"instance-type", "ec2", true},
		{"instance-type", "rds", false},
		{"multi-az", "rds_cluster", true},
		{"lb-type", "gwlb", true},
		{"lb-type", "ec2", false},
	}
	for _, c := range cases {
		if got := HasType(c.flag, c.resourceType); got != c.want {
			t.Errorf("HasType(%q, %q) = %v, want %v", c.flag, c.resourceType, got, c.want)
		}
	}
}

func TestPathFor(t *testing.T) {
	path, ok := PathFor("root-volume-size", "aws_instance")
	if !ok {
		t.Fatal("PathFor(root-volume-size, aws_instance) not found")
	}
	want := []string{"root_block_device", "volume_size"}
	if len(path) != len(want) || path[0] != want[0] || path[1] != want[1] {
		t.Errorf("PathFor(root-volume-size, aws_instance) = %v, want %v", path, want)
	}
}

func TestPathFor_WildcardTFType(t *testing.T) {
	// "count" maps Type=ec2 (what-if restriction) to TFType="*" (writeback
	// patches count= regardless of the target's real Terraform type, since
	// it's a meta-argument every resource block accepts).
	path, ok := PathFor("count", "aws_db_instance")
	if !ok {
		t.Fatal("PathFor(count, aws_db_instance) should match via the \"*\" wildcard")
	}
	if len(path) != 1 || path[0] != "count" {
		t.Errorf("PathFor(count, aws_db_instance) = %v, want [count]", path)
	}
}

func TestPathFor_WhatIfOnlyFlagHasNoPath(t *testing.T) {
	// "os" applies to ec2 for what-if but has no --write-changes mapping.
	if _, ok := PathFor("os", "aws_instance"); ok {
		t.Error("PathFor(os, aws_instance) should be not-ok: os has no writeback path")
	}
}

func TestPathFor_TypeCompatibleButNoWritebackPath(t *testing.T) {
	// "iops" applies to rds_cluster/ec2 for what-if, but only rds/ebs have a
	// writeback path — rds_cluster/ec2 must report not-ok, not silently
	// match some other entry.
	if _, ok := PathFor("iops", "aws_rds_cluster"); ok {
		t.Error("PathFor(iops, aws_rds_cluster) should be not-ok: no writeback path declared for rds_cluster")
	}
}

func TestWritebackSupported(t *testing.T) {
	if !WritebackSupported("instance-type") {
		t.Error("WritebackSupported(instance-type) should be true: it has a Path for ec2/aws_instance")
	}
	if WritebackSupported("os") {
		t.Error("WritebackSupported(os) should be false: os is what-if-only, no FlagTarget carries a Path")
	}
	if WritebackSupported("hours-per-month") {
		t.Error("WritebackSupported(hours-per-month) should be false: no registry entry at all")
	}
	// iops has a Path for rds/ebs but not for rds_cluster/ec2 — the flag as
	// a whole must still report supported (at least one type has a path),
	// distinct from PathFor's per-type answer.
	if !WritebackSupported("iops") {
		t.Error("WritebackSupported(iops) should be true: rds and ebs both carry a Path")
	}
}

func TestPathFor_UnknownFlag(t *testing.T) {
	if _, ok := PathFor("hours-per-month", "aws_instance"); ok {
		t.Error("PathFor(hours-per-month, ...) should be not-ok: flag has no registry entry at all")
	}
}

// TestInstanceClassDistinguishesRDSFromCluster guards a subtle, easy-to-flatten
// distinction: instance-class's rds_cluster target patches
// aws_rds_cluster_instance (the per-instance resource, e.g. an Aurora
// writer/reader), NOT aws_rds_cluster (the cluster resource itself, which
// several *other* flags like allocated-storage/multi-az DO patch) — Aurora's
// instance_class genuinely lives on a different resource than its
// allocated_storage/multi_az/backup_retention_period.
func TestInstanceClassDistinguishesRDSFromCluster(t *testing.T) {
	if _, ok := PathFor("instance-class", "aws_rds_cluster"); ok {
		t.Error("PathFor(instance-class, aws_rds_cluster) should be not-ok: instance_class lives on aws_rds_cluster_instance, not aws_rds_cluster")
	}
	path, ok := PathFor("instance-class", "aws_rds_cluster_instance")
	if !ok || len(path) != 1 || path[0] != "instance_class" {
		t.Errorf("PathFor(instance-class, aws_rds_cluster_instance) = %v, %v, want [instance_class], true", path, ok)
	}
}
