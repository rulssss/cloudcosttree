// FinanzasRosa, model D: S3 + CloudFront + API Gateway + VPC Link + ECS Fargate.
// The frontend is the same as model B. The compute changes: the Lambda goes
// away and the same handler runs in a container.
//
//   API Gateway HTTP API (JWT, throttling, CORS) --> VPC Link --> Cloud Map
//   (SRV record) --> ECS Fargate task (0.25 vCPU, 512 MB, x86_64, :8080).
//   New VPC: 2 AZs, isolated private subnets, NO NAT. Data and AI through
//   VPC endpoints: DynamoDB + S3 (gateway), ECR, Logs and Bedrock
//   (interface). No cold starts, but a fixed hourly cost.
import { RemovalPolicy, Stack, StackProps } from "aws-cdk-lib";
import * as apigw from "aws-cdk-lib/aws-apigatewayv2";
import { HttpJwtAuthorizer } from "aws-cdk-lib/aws-apigatewayv2-authorizers";
import { HttpServiceDiscoveryIntegration } from "aws-cdk-lib/aws-apigatewayv2-integrations";
import * as cloudfront from "aws-cdk-lib/aws-cloudfront";
import * as origins from "aws-cdk-lib/aws-cloudfront-origins";
import * as cognito from "aws-cdk-lib/aws-cognito";
import * as dynamodb from "aws-cdk-lib/aws-dynamodb";
import * as ec2 from "aws-cdk-lib/aws-ec2";
import * as ecr from "aws-cdk-lib/aws-ecr";
import * as ecs from "aws-cdk-lib/aws-ecs";
import * as iam from "aws-cdk-lib/aws-iam";
import * as logs from "aws-cdk-lib/aws-logs";
import * as s3 from "aws-cdk-lib/aws-s3";
import * as s3deploy from "aws-cdk-lib/aws-s3-deployment";
import * as servicediscovery from "aws-cdk-lib/aws-servicediscovery";
import { Construct } from "constructs";

export class FinanzasArqDStack extends Stack {
  constructor(scope: Construct, id: string, props?: StackProps) {
    super(scope, id, props);

    // --- Frontend (same as model B) ---
    const site = new s3.Bucket(this, "Site", {
      blockPublicAccess: s3.BlockPublicAccess.BLOCK_ALL,
      enforceSSL: true,
      removalPolicy: RemovalPolicy.DESTROY,
      autoDeleteObjects: true,
    });
    const spaRoutes = new cloudfront.Function(this, "SpaRoutes", {
      code: cloudfront.FunctionCode.fromInline(
        "function handler(event) { var r = event.request; if (r.uri.indexOf('.') === -1) { r.uri = '/index.html'; } return r; }",
      ),
    });
    const cdn = new cloudfront.Distribution(this, "Cdn", {
      defaultRootObject: "index.html",
      defaultBehavior: {
        origin: origins.S3BucketOrigin.withOriginAccessControl(site),
        viewerProtocolPolicy: cloudfront.ViewerProtocolPolicy.REDIRECT_TO_HTTPS,
        responseHeadersPolicy: cloudfront.ResponseHeadersPolicy.SECURITY_HEADERS,
        functionAssociations: [{ function: spaRoutes, eventType: cloudfront.FunctionEventType.VIEWER_REQUEST }],
      },
    });
    new s3deploy.BucketDeployment(this, "DeploySpa", {
      destinationBucket: site,
      sources: [s3deploy.Source.data("index.html", "<!doctype html><title>FinanzasRosa</title>")],
      distribution: cdn,
    });
    const appUrl = `https://${cdn.distributionDomainName}`;

    // --- Data and login (same as model B) ---
    const table = new dynamodb.Table(this, "Data", {
      tableName: "finanzas-arq-d",
      partitionKey: { name: "PK", type: dynamodb.AttributeType.STRING },
      sortKey: { name: "SK", type: dynamodb.AttributeType.STRING },
      billingMode: dynamodb.BillingMode.PAY_PER_REQUEST,
      removalPolicy: RemovalPolicy.DESTROY,
    });
    const users = new cognito.UserPool(this, "Users", {
      selfSignUpEnabled: true,
      signInAliases: { email: true },
      mfa: cognito.Mfa.REQUIRED,
      mfaSecondFactor: { otp: true, sms: false },
      removalPolicy: RemovalPolicy.DESTROY,
    });
    users.addDomain("HostedUi", { cognitoDomain: { domainPrefix: "finanzas-arq-d" } });
    const spaClient = users.addClient("Spa", {
      generateSecret: false,
      oAuth: {
        flows: { authorizationCodeGrant: true },
        scopes: [cognito.OAuthScope.OPENID, cognito.OAuthScope.EMAIL],
        callbackUrls: [`${appUrl}/callback`],
      },
    });

    // --- New VPC: 2 AZs, isolated private subnets, no NAT ---
    const vpc = new ec2.Vpc(this, "Vpc", {
      maxAzs: 2,
      natGateways: 0,
      subnetConfiguration: [{ name: "private", subnetType: ec2.SubnetType.PRIVATE_ISOLATED, cidrMask: 24 }],
    });
    vpc.addGatewayEndpoint("DynamoDb", { service: ec2.GatewayVpcEndpointAwsService.DYNAMODB });
    vpc.addGatewayEndpoint("S3", { service: ec2.GatewayVpcEndpointAwsService.S3 });
    for (const [name, service] of [
      ["EcrApi", ec2.InterfaceVpcEndpointAwsService.ECR],
      ["EcrDocker", ec2.InterfaceVpcEndpointAwsService.ECR_DOCKER],
      ["Logs", ec2.InterfaceVpcEndpointAwsService.CLOUDWATCH_LOGS],
      ["Bedrock", ec2.InterfaceVpcEndpointAwsService.BEDROCK_RUNTIME],
    ] as const) {
      vpc.addInterfaceEndpoint(name, { service });
    }

    // --- The backend image repository (CDK assets) ---
    const repo = new ecr.Repository(this, "Backend", {
      repositoryName: "finanzas-arq-d-backend",
      removalPolicy: RemovalPolicy.DESTROY,
      emptyOnDelete: true,
    });

    // --- ECS Fargate behind Cloud Map ---
    const namespace = new servicediscovery.PrivateDnsNamespace(this, "Namespace", {
      name: "finanzas.internal",
      vpc,
    });
    const cluster = new ecs.Cluster(this, "Cluster", { vpc });
    const task = new ecs.FargateTaskDefinition(this, "Task", {
      cpu: 256,
      memoryLimitMiB: 512,
      runtimePlatform: {
        cpuArchitecture: ecs.CpuArchitecture.X86_64,
        operatingSystemFamily: ecs.OperatingSystemFamily.LINUX,
      },
    });
    task.addContainer("Server", {
      image: ecs.ContainerImage.fromEcrRepository(repo, "latest"),
      portMappings: [{ containerPort: 8080 }],
      environment: { TABLE_NAME: table.tableName },
      logging: ecs.LogDrivers.awsLogs({
        streamPrefix: "server",
        logGroup: new logs.LogGroup(this, "ServerLogs", {
          retention: logs.RetentionDays.ONE_MONTH,
          removalPolicy: RemovalPolicy.DESTROY,
        }),
      }),
    });
    table.grantReadWriteData(task.taskRole);
    task.taskRole.addToPrincipalPolicy(new iam.PolicyStatement({
      actions: ["bedrock:InvokeModel", "bedrock:Converse"],
      resources: ["*"],
    }));

    const linkSg = new ec2.SecurityGroup(this, "VpcLinkSg", { vpc });
    const serviceSg = new ec2.SecurityGroup(this, "ServiceSg", { vpc });
    serviceSg.addIngressRule(linkSg, ec2.Port.tcp(8080), "only from the VPC Link");

    const service = new ecs.FargateService(this, "Service", {
      cluster,
      taskDefinition: task,
      desiredCount: 1,
      assignPublicIp: false,
      securityGroups: [serviceSg],
      vpcSubnets: { subnetType: ec2.SubnetType.PRIVATE_ISOLATED },
      cloudMapOptions: {
        cloudMapNamespace: namespace,
        name: "api",
        dnsRecordType: servicediscovery.DnsRecordType.SRV,
        containerPort: 8080,
      },
    });

    // --- API Gateway HTTP API --> VPC Link --> Cloud Map ---
    const vpcLink = new apigw.VpcLink(this, "VpcLink", {
      vpc,
      subnets: { subnetType: ec2.SubnetType.PRIVATE_ISOLATED },
      securityGroups: [linkSg],
    });
    const httpApi = new apigw.HttpApi(this, "HttpApi", {
      corsPreflight: {
        allowOrigins: [appUrl],
        allowHeaders: ["authorization", "content-type"],
        allowMethods: [apigw.CorsHttpMethod.ANY],
      },
      defaultAuthorizer: new HttpJwtAuthorizer("Jwt", users.userPoolProviderUrl, {
        jwtAudience: [spaClient.userPoolClientId],
      }),
      defaultIntegration: new HttpServiceDiscoveryIntegration("ToFargate", service.cloudMapService!, {
        vpcLink,
      }),
    });
    const stage = httpApi.defaultStage!.node.defaultChild as apigw.CfnStage;
    stage.defaultRouteSettings = { throttlingRateLimit: 20, throttlingBurstLimit: 40 };
  }
}
