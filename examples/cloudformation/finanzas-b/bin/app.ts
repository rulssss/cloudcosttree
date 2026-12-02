import { App } from "aws-cdk-lib";
import { FinanzasArqBStack } from "../lib/stack";

const app = new App();
new FinanzasArqBStack(app, "FinanzasRosa-arq-b", { env: { region: "us-east-1" } });
app.synth();
