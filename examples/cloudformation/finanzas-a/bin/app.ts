import { App } from "aws-cdk-lib";
import { FinanzasArqAStack } from "../lib/stack";

const app = new App();
new FinanzasArqAStack(app, "FinanzasRosa-arq-a", { env: { region: "us-east-1" } });
app.synth();
