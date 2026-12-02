import { App } from "aws-cdk-lib";
import { FinanzasArqDStack } from "../lib/stack";

const app = new App();
new FinanzasArqDStack(app, "FinanzasRosa-arq-d", { env: { region: "us-east-1" } });
app.synth();
