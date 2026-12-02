import * as fs from "fs";
import * as path from "path";
import { EditorView, VSBrowser, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real command-driven E2E for "CloudCostTree: Generate IAM Policy" — the
// standalone command (extension.ts), not the panel toolbar button, since
// this is the path that must work with NO cost-analysis panel ever opened
// (see panel.ts's generateIAMPolicyFor doc comment for why the two share
// one implementation). Uses a real .tf fixture, not the native YAML schema
// the other e2e specs use — see iam-demo.tf's own comment for why that's
// safe here (no live `terraform plan` involved).
describe("CloudCostTree — Generate IAM Policy (standalone command)", function () {
  this.timeout(180000);

  const fixtureDir = path.join(__dirname, "..", "test-e2e", "fixtures");
  const fixture = path.join(fixtureDir, "iam-demo.tf");
  const outputFile = path.join(fixtureDir, "iam-demo_cct-iam-policy.json");
  const reviewFile = path.join(fixtureDir, "iam-demo_cct-iam-policy.privesc.txt");
  const scopeNotesFile = path.join(fixtureDir, "iam-demo_cct-iam-policy.scope-notes.txt");

  let browser: VSBrowser;

  before(async () => {
    fs.rmSync(outputFile, { force: true });
    fs.rmSync(reviewFile, { force: true });
    fs.rmSync(scopeNotesFile, { force: true });
    browser = VSBrowser.instance;
    await browser.openResources(fixture);
  });

  after(async () => {
    fs.rmSync(outputFile, { force: true });
    fs.rmSync(reviewFile, { force: true });
    fs.rmSync(scopeNotesFile, { force: true });
    await new EditorView().closeAllEditors();
  });

  it("writes a real IAM policy JSON next to the input and opens it", async () => {
    const workbench = new Workbench();
    await workbench.executeCommand("CloudCostTree: Generate IAM Policy");
    await browser.driver.sleep(3000);

    expect(fs.existsSync(outputFile), `expected ${outputFile} to exist`).to.be.true;
    const policy = JSON.parse(fs.readFileSync(outputFile, "utf8"));
    expect(policy.Version).to.equal("2012-10-17");
    expect(policy.Statement).to.have.lengthOf(1);
    expect(policy.Statement[0].Action).to.include("s3:CreateBucket");
    expect(policy.Statement[0].Action).to.include("iam:CreateRole");
    expect(policy.Statement[0].Resource).to.equal("*");

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    expect(titles.some((t) => t.includes("iam-demo_cct-iam-policy.json")), `expected the generated policy to open in an editor, got: ${titles}`).to.be
      .true;
  });

  it("writes the privilege-escalation review beside the policy", async () => {
    // The fixture's aws_iam_role pulls in iam:UpdateAssumeRolePolicy, a
    // documented escalation vector on "Resource": "*", so the CLI drops a
    // sibling .privesc.txt — the disclosure a consumer that keeps only the
    // .json (this exact flow) would otherwise never see.
    expect(fs.existsSync(reviewFile), `expected ${reviewFile} to exist`).to.be.true;
    const review = fs.readFileSync(reviewFile, "utf8");
    expect(review).to.include("Privilege-escalation review");
    expect(review).to.include("UpdateRolePolicyToAssumeIt");
    expect(review).to.include("iam-demo_cct-iam-policy.json");
  });
});
