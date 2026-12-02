// FinanzasRosa, model B: S3 + CloudFront + API Gateway + Lambda.
// Same serverless API as model A; the SPA moves into the stack:
//
//   SPA: private S3 bucket (only through CloudFront, Origin Access Control)
//   + CloudFront (security headers, a CloudFront Function that rewrites
//   extension-less routes to /index.html), deployed with BucketDeployment.
//   API: API Gateway HTTP API (JWT authorizer, CORS = the CloudFront
//   domain) --> Lambda (Node 22, arm64, 29 s) --> DynamoDB + Bedrock.
//   The API is NOT behind CloudFront: that would create a CloudFormation
//   cycle (Cognito callback -> CloudFront -> API -> authorizer -> client).
import { Duration, RemovalPolicy, Stack, StackProps } from "aws-cdk-lib";
import * as apigw from "aws-cdk-lib/aws-apigatewayv2";
import { HttpJwtAuthorizer } from "aws-cdk-lib/aws-apigatewayv2-authorizers";
import { HttpLambdaIntegration } from "aws-cdk-lib/aws-apigatewayv2-integrations";
import * as cloudfront from "aws-cdk-lib/aws-cloudfront";
import * as origins from "aws-cdk-lib/aws-cloudfront-origins";
import * as cognito from "aws-cdk-lib/aws-cognito";
import * as dynamodb from "aws-cdk-lib/aws-dynamodb";
import * as iam from "aws-cdk-lib/aws-iam";
import * as lambda from "aws-cdk-lib/aws-lambda";
import * as s3 from "aws-cdk-lib/aws-s3";
import * as s3deploy from "aws-cdk-lib/aws-s3-deployment";
import { Construct } from "constructs";

export class FinanzasArqBStack extends Stack {
  constructor(scope: Construct, id: string, props?: StackProps) {
    super(scope, id, props);

    // --- Frontend: private S3 + CloudFront (OAC) ---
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

    // --- Data ---
    const table = new dynamodb.Table(this, "Data", {
      tableName: "finanzas-arq-b",
      partitionKey: { name: "PK", type: dynamodb.AttributeType.STRING },
      sortKey: { name: "SK", type: dynamodb.AttributeType.STRING },
      billingMode: dynamodb.BillingMode.PAY_PER_REQUEST,
      removalPolicy: RemovalPolicy.DESTROY,
    });

    // --- Login ---
    const users = new cognito.UserPool(this, "Users", {
      selfSignUpEnabled: true,
      signInAliases: { email: true },
      mfa: cognito.Mfa.REQUIRED,
      mfaSecondFactor: { otp: true, sms: false },
      removalPolicy: RemovalPolicy.DESTROY,
    });
    users.addDomain("HostedUi", { cognitoDomain: { domainPrefix: "finanzas-arq-b" } });
    const spaClient = users.addClient("Spa", {
      generateSecret: false,
      oAuth: {
        flows: { authorizationCodeGrant: true },
        scopes: [cognito.OAuthScope.OPENID, cognito.OAuthScope.EMAIL],
        callbackUrls: [`${appUrl}/callback`],
      },
    });

    // --- API ---
    const api = new lambda.Function(this, "Api", {
      runtime: lambda.Runtime.NODEJS_22_X,
      architecture: lambda.Architecture.ARM_64,
      timeout: Duration.seconds(29),
      handler: "index.handler",
      code: lambda.Code.fromInline("exports.handler = async () => ({ statusCode: 200, body: 'ok' });"),
      environment: { TABLE_NAME: table.tableName },
    });
    table.grantReadWriteData(api);
    api.addToRolePolicy(new iam.PolicyStatement({
      actions: ["bedrock:InvokeModel", "bedrock:Converse"],
      resources: ["*"],
    }));

    const httpApi = new apigw.HttpApi(this, "HttpApi", {
      corsPreflight: {
        allowOrigins: [appUrl],
        allowHeaders: ["authorization", "content-type"],
        allowMethods: [apigw.CorsHttpMethod.ANY],
      },
      defaultAuthorizer: new HttpJwtAuthorizer("Jwt", users.userPoolProviderUrl, {
        jwtAudience: [spaClient.userPoolClientId],
      }),
      defaultIntegration: new HttpLambdaIntegration("ApiIntegration", api),
    });
    const stage = httpApi.defaultStage!.node.defaultChild as apigw.CfnStage;
    stage.defaultRouteSettings = { throttlingRateLimit: 20, throttlingBurstLimit: 40 };
  }
}
