// Metadata describing the CLI's --whatif flag vocabulary, scoped by
// resource type, so the webview's what-if form only offers fields that
// actually apply to the clicked resource. This is UI metadata only — the
// actual simulation logic lives entirely in pkg/tree/whatif.go; this file
// must never reimplement it, only describe which flag names/kinds exist.
//
// Keep the flag *names* in sync with cli.go's whatIfValueFlags/
// whatIfBooleanFlags — they're passed to the CLI verbatim as `--<key>
// <value>`.

// "searchable-select" is like "select" but its real options list (1,300+
// EC2 instance types, 250+ RDS instance classes as of the Bulk API
// migration — far too many for a plain <select>) comes from the CLI's
// `list-instance-types` at click time via a native VS Code QuickPick, not
// from this file's `options` array — see panel.ts's openInstanceTypePicker.
export type WhatIfFieldKind = "number" | "select" | "boolean" | "searchable-select";

export interface WhatIfFieldDef {
  key: string;
  label: string;
  kind: WhatIfFieldKind;
  options?: string[];
  /** Numeric fields accept +N / -N deltas in addition to an absolute value — see cli.go's numeric operand parsing. */
  supportsDelta?: boolean;
  /** "searchable-select" only: which list `list-instance-types` returns to search — see InstanceTypesResult. */
  instanceCatalog?: "ec2" | "rds";
}

// resourceTypeFields maps a lowercase model.Resource.Type to the what-if
// fields relevant to it. "*" entries apply to every resource type.
const commonFields: WhatIfFieldDef[] = [{ key: "hours-per-month", label: "Hours/month", kind: "number" }];

// A Fargate task's size (pkg/tree/whatif.go's ecs-vcpu / ecs-memory), shared
// by ecs_service and ecs_task_definition.
const ecsTaskSizeFields: WhatIfFieldDef[] = [
  { key: "ecs-vcpu", label: "Task vCPU", kind: "number", supportsDelta: true },
  { key: "ecs-memory", label: "Task memory (GB)", kind: "number", supportsDelta: true },
];

// The lb-type/lb-scheme pair is identical across all four load balancer
// types pkg/tree/whatif.go's flagCompatibleTypes lists ("elb", "alb",
// "nlb", "gwlb") — defined once and reused so the four entries below can
// never drift out of sync with each other the way separate copies did.
const loadBalancerFields: WhatIfFieldDef[] = [
  { key: "lb-type", label: "Load balancer type", kind: "select", options: ["application", "network", "gateway"] },
  { key: "lb-scheme", label: "Scheme", kind: "select", options: ["internet-facing", "internal"] },
];

// The full storage/compute field set rds and rds_cluster share — verified
// against pkg/tree/whatif.go's flagCompatibleTypes, where every one of
// these flags' compatible-type list names both "rds" and "rds_cluster"
// together, never one without the other.
const rdsFields: WhatIfFieldDef[] = [
  { key: "instance-class", label: "Instance class", kind: "searchable-select", instanceCatalog: "rds" },
  { key: "allocated-storage", label: "Allocated storage (GB)", kind: "number", supportsDelta: true },
  { key: "storage-type", label: "Storage type", kind: "select", options: ["gp2", "gp3", "io1", "io2"] },
  { key: "iops", label: "IOPS", kind: "number", supportsDelta: true },
  { key: "throughput", label: "Throughput (MB/s)", kind: "number", supportsDelta: true },
  { key: "snapshot-size", label: "Snapshot size (GB)", kind: "number", supportsDelta: true },
  { key: "multi-az", label: "Multi-AZ", kind: "boolean" },
  { key: "no-multi-az", label: "Disable Multi-AZ", kind: "boolean" },
  { key: "rds-backup-retention", label: "Backup retention (days)", kind: "number", supportsDelta: true },
  { key: "backup-storage", label: "Backup storage (GB)", kind: "number", supportsDelta: true },
];

const resourceTypeFields: Record<string, WhatIfFieldDef[]> = {
  ec2: [
    { key: "instance-type", label: "Instance type", kind: "searchable-select", instanceCatalog: "ec2" },
    { key: "os", label: "OS", kind: "select", options: ["linux", "windows", "rhel", "sles"] },
    { key: "count", label: "Count", kind: "number", supportsDelta: true },
    { key: "desired-capacity", label: "Desired capacity (ASG)", kind: "number", supportsDelta: true },
    { key: "auto-scaling-min", label: "Auto Scaling min", kind: "number", supportsDelta: true },
    { key: "auto-scaling-max", label: "Auto Scaling max", kind: "number", supportsDelta: true },
    { key: "root-volume-size", label: "Root volume size (GB)", kind: "number", supportsDelta: true },
    { key: "root-volume-type", label: "Root volume type", kind: "select", options: ["gp2", "gp3", "io1", "io2", "st1", "sc1"] },
    // iops/throughput on an ec2 resource simulate its root volume's own
    // provisioned IOPS/throughput (see whatif.go's "ec2 is included
    // alongside rds/rds_cluster/ebs" comment) — distinct from
    // root-volume-size/-type above, but the same underlying field.
    { key: "iops", label: "Root volume IOPS", kind: "number", supportsDelta: true },
    { key: "throughput", label: "Root volume throughput (MB/s)", kind: "number", supportsDelta: true },
  ],
  ebs: [
    { key: "volume-size", label: "Volume size (GB)", kind: "number", supportsDelta: true },
    { key: "volume-type", label: "Volume type", kind: "select", options: ["gp2", "gp3", "io1", "io2", "st1", "sc1"] },
    { key: "iops", label: "IOPS", kind: "number", supportsDelta: true },
    { key: "throughput", label: "Throughput (MB/s)", kind: "number", supportsDelta: true },
    { key: "snapshot-size", label: "Snapshot size (GB)", kind: "number", supportsDelta: true },
    { key: "retention-days", label: "Retention (days)", kind: "number", supportsDelta: true },
  ],
  rds: rdsFields,
  rds_cluster: rdsFields,
  dynamodb_table: [
    { key: "dynamo-mode", label: "Capacity mode", kind: "select", options: ["provisioned", "on-demand"] },
    { key: "dynamo-rcu", label: "Read capacity units", kind: "number", supportsDelta: true },
    { key: "dynamo-wcu", label: "Write capacity units", kind: "number", supportsDelta: true },
    { key: "table-class", label: "Table class", kind: "select", options: ["standard", "standard-infrequent-access"] },
    { key: "retention-days", label: "Retention (days)", kind: "number", supportsDelta: true },
  ],
  nat_gateway: [
    // "public"/"private" per cli.go's own --help text — not "gateway"/
    // "instance" (a plausible-sounding but wrong guess this had before,
    // which the CLI rejected with "invalid value for --nat-type").
    { key: "nat-type", label: "NAT type", kind: "select", options: ["public", "private"] },
    { key: "nat-data", label: "Data processed (GB)", kind: "number", supportsDelta: true },
  ],
  elb: loadBalancerFields,
  alb: loadBalancerFields,
  nlb: loadBalancerFields,
  gwlb: loadBalancerFields,
  // The real resource type is "s3_bucket" (see pkg/model.Resource.Type as
  // set by every parser) — never bare "s3", which never matches anything
  // fieldsFor looks up and silently left every S3 bucket's what-if form
  // with no retention-days field at all.
  s3_bucket: [{ key: "retention-days", label: "Retention (days)", kind: "number", supportsDelta: true }],
  cloudwatch_log_group: [{ key: "retention-days", label: "Retention (days)", kind: "number", supportsDelta: true }],
  lambda_function: [{ key: "lambda-memory", label: "Memory (MB)", kind: "number", supportsDelta: true }],
  // Fargate task size (--ecs-vcpu / --ecs-memory). The CLI rejects them on
  // an EC2-launch-type service, whose cost is its instances'.
  ecs_service: ecsTaskSizeFields,
  ecs_task_definition: ecsTaskSizeFields,
};

/** fieldsFor returns the what-if fields applicable to a resource type, common fields last. */
export function fieldsFor(resourceType: string): WhatIfFieldDef[] {
  const specific = resourceTypeFields[resourceType.toLowerCase()] ?? [];
  return [...specific, ...commonFields];
}
