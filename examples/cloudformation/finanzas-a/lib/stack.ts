// FinanzasRosa, model A: Amplify + API Gateway + Lambda (the original).
// The Amplify Hosting app lives OUTSIDE this stack (a script creates it
// before `cdk deploy`); see ../amplify/main.tf.
//
//   SPA (Amplify) --Bearer JWT--> API Gateway HTTP API (JWT authorizer,
//   CORS, 20 rps) --> Lambda "api" router (Node 22, arm64, 29 s)
//   --> DynamoDB (PK = USER#<sub>) and, optionally, Bedrock (Converse).
//   Login: Cognito Hosted UI, MFA TOTP, OAuth2 + PKCE.
import { Duration, RemovalPolicy, Stack, StackProps } from "aws-cdk-lib";
import * as apigw from "aws-cdk-lib/aws-apigatewayv2";
import { HttpJwtAuthorizer } from "aws-cdk-lib/aws-apigatewayv2-authorizers";
import { HttpLambdaIntegration } from "aws-cdk-lib/aws-apigatewayv2-integrations";
import * as cognito from "aws-cdk-lib/aws-cognito";
import * as dynamodb from "aws-cdk-lib/aws-dynamodb";
import * as iam from "aws-cdk-lib/aws-iam";
import * as lambda from "aws-cdk-lib/aws-lambda";
import { Construct } from "constructs";

export class FinanzasArqAStack extends Stack {
  constructor(scope: Construct, id: string, props?: StackProps) {
    super(scope, id, props);

    const table = new dynamodb.Table(this, "Data", {
      tableName: "finanzas-arq-a",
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
    users.addDomain("HostedUi", { cognitoDomain: { domainPrefix: "finanzas-arq-a" } });
    const spaClient = users.addClient("Spa", {
      generateSecret: false,
      oAuth: {
        flows: { authorizationCodeGrant: true },
        scopes: [cognito.OAuthScope.OPENID, cognito.OAuthScope.EMAIL],
        callbackUrls: ["https://main.example.amplifyapp.com/callback"],
      },
    });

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
        allowOrigins: ["https://main.example.amplifyapp.com"],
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
