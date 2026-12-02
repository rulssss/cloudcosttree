// Pulumi equivalent of examples/terraform/full-stack/main.tf -- same resource
// types (aws.ec2.Vpc/Subnet/SecurityGroup/Instance/NatGateway, aws.ebs.Volume,
// aws.s3.Bucket, aws.rds.Instance, aws.dynamodb.Table, aws.iam.Role,
// aws.lambda.Function, aws.lb.LoadBalancer, aws.elasticache.Cluster,
// aws.efs.FileSystem, aws.cloudfront.Distribution) so `cloudcosttree iam`
// run against this and against full-stack-demo should produce the same
// unmapped set (aws_ebs_volume, aws_efs_file_system) and equivalent IAM
// actions for everything else. See stack-export.json's own header comment
// for why that file is a hand-authored fixture rather than real
// `pulumi stack export` output.
import * as aws from "@pulumi/aws";

const vpc = new aws.ec2.Vpc("main", {
  cidrBlock: "10.0.0.0/16",
  tags: { Name: "cloudcosttree-demo" },
});

const publicSubnet = new aws.ec2.Subnet("public", {
  vpcId: vpc.id,
  cidrBlock: "10.0.1.0/24",
  availabilityZone: "us-east-1a",
});

const privateSubnet = new aws.ec2.Subnet("private", {
  vpcId: vpc.id,
  cidrBlock: "10.0.2.0/24",
  availabilityZone: "us-east-1b",
});

const webSg = new aws.ec2.SecurityGroup("web", {
  vpcId: vpc.id,
  ingress: [{ fromPort: 443, toPort: 443, protocol: "tcp", cidrBlocks: ["0.0.0.0/0"] }],
});

const webInstance = new aws.ec2.Instance("web", {
  ami: "ami-0c101f26f147fa7fd",
  instanceType: "t3.medium",
  subnetId: publicSubnet.id,
  vpcSecurityGroupIds: [webSg.id],
  rootBlockDevice: { volumeSize: 30, volumeType: "gp3" },
  tags: { Name: "cloudcosttree-demo-web" },
});

const dataVolume = new aws.ebs.Volume("data", {
  availabilityZone: "us-east-1a",
  size: 100,
  type: "gp3",
});

const assetsBucket = new aws.s3.Bucket("assets", {
  bucket: "cloudcosttree-demo-assets",
});

const primaryDb = new aws.rds.Instance("primary", {
  identifier: "cloudcosttree-demo-db",
  engine: "postgres",
  instanceClass: "db.t3.medium",
  allocatedStorage: 50,
  storageType: "gp3",
  multiAz: true,
  backupRetentionPeriod: 7,
  username: "app",
  password: "changeme-in-a-real-deploy",
  skipFinalSnapshot: true,
});

const sessionsTable = new aws.dynamodb.Table("sessions", {
  name: "cloudcosttree-demo-sessions",
  billingMode: "PAY_PER_REQUEST",
  hashKey: "id",
  attributes: [{ name: "id", type: "S" }],
});

const lambdaExecRole = new aws.iam.Role("lambda_exec", {
  name: "cloudcosttree-demo-lambda-exec",
  assumeRolePolicy: JSON.stringify({
    Version: "2012-10-17",
    Statement: [{ Action: "sts:AssumeRole", Effect: "Allow", Principal: { Service: "lambda.amazonaws.com" } }],
  }),
});

const apiFunction = new aws.lambda.Function("api", {
  name: "cloudcosttree-demo-api",
  role: lambdaExecRole.arn,
  runtime: "python3.12",
  handler: "app.handler",
  memorySize: 512,
  timeout: 10,
  code: new (require("@pulumi/pulumi").asset.FileArchive)("lambda.zip"),
});

const appLb = new aws.lb.LoadBalancer("app", {
  name: "cloudcosttree-demo-alb",
  loadBalancerType: "application",
  subnets: [publicSubnet.id, privateSubnet.id],
});

const natGateway = new aws.ec2.NatGateway("main", {
  subnetId: publicSubnet.id,
  allocationId: "eipalloc-demo",
});

const cache = new aws.elasticache.Cluster("cache", {
  clusterId: "cloudcosttree-demo-cache",
  engine: "redis",
  nodeType: "cache.t3.medium",
  numCacheNodes: 1,
});

const sharedEfs = new aws.efs.FileSystem("shared", {
  creationToken: "cloudcosttree-demo-efs",
});

const cdn = new aws.cloudfront.Distribution("cdn", {
  enabled: true,
  origins: [{ domainName: assetsBucket.bucketRegionalDomainName, originId: "assets" }],
  defaultCacheBehavior: {
    targetOriginId: "assets",
    viewerProtocolPolicy: "redirect-to-https",
    allowedMethods: ["GET", "HEAD"],
    cachedMethods: ["GET", "HEAD"],
    forwardedValues: { queryString: false, cookies: { forward: "none" } },
  },
  restrictions: { geoRestriction: { restrictionType: "none" } },
  viewerCertificate: { cloudfrontDefaultCertificate: true },
});
