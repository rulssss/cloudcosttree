// Minimal CDK app demonstrating CloudCostTree's CDK support: the same
// CloudFormation parser that already reads a hand-written template also
// reads whatever `cdk synth` produces, with no CDK-specific code of its
// own. Covers the four resource types CloudCostTree already prices (EC2,
// RDS, S3, EBS) via a mix of L2 (ec2.Instance, rds.DatabaseInstance,
// s3.Bucket) and L1 (ec2.CfnVolume) constructs, plus one deliberate
// cross-resource reference (the RDS instance's security group) to exercise
// the one known CDK-relevant limitation: Fn::GetAtt isn't resolved, so that
// property reads as empty rather than erroring. Not deployed anywhere —
// used with `cdk synth` then `cloudcosttree cdk.out/CdkDemoStack.template.json`,
// which only needs the synthesized template, never a live AWS account.
import * as cdk from 'aws-cdk-lib/core';
import { Construct } from 'constructs';
import * as ec2 from 'aws-cdk-lib/aws-ec2';
import * as rds from 'aws-cdk-lib/aws-rds';
import * as s3 from 'aws-cdk-lib/aws-s3';

export class CdkDemoStack extends cdk.Stack {
  constructor(scope: Construct, id: string, props?: cdk.StackProps) {
    super(scope, id, props);

    const vpc = new ec2.Vpc(this, 'DemoVpc', { maxAzs: 2, natGateways: 0 });

    // L2 security group — RDS's cross-reference to this below is emitted as
    // Fn::GetAtt, the exact intrinsic this tool's CloudFormation parser
    // doesn't resolve (documented, pre-existing limitation).
    const dbSecurityGroup = new ec2.SecurityGroup(this, 'DbSecurityGroup', { vpc });

    // L2 EC2 instance — a straightforward, literal-valued resource.
    new ec2.Instance(this, 'WebServer', {
      vpc,
      instanceType: ec2.InstanceType.of(ec2.InstanceClass.M5, ec2.InstanceSize.LARGE),
      machineImage: ec2.MachineImage.latestAmazonLinux2023(),
    });

    // L2 RDS instance — its securityGroups property references the L2
    // SecurityGroup construct above via Fn::GetAtt.
    new rds.DatabaseInstance(this, 'Database', {
      vpc,
      engine: rds.DatabaseInstanceEngine.postgres({ version: rds.PostgresEngineVersion.VER_16 }),
      instanceType: ec2.InstanceType.of(ec2.InstanceClass.M5, ec2.InstanceSize.LARGE),
      securityGroups: [dbSecurityGroup],
      allocatedStorage: 100,
      vpcSubnets: { subnetType: ec2.SubnetType.PUBLIC },
    });

    // L2 S3 bucket — literal-valued.
    new s3.Bucket(this, 'DataBucket', {
      versioned: true,
    });

    // L1 (Cfn*) EBS volume — direct AWS::EC2::Volume, literal-valued.
    new ec2.CfnVolume(this, 'ExtraVolume', {
      availabilityZone: vpc.availabilityZones[0],
      size: 100,
      volumeType: 'gp3',
    });
  }
}
