import * as fs from "fs";
import * as path from "path";
import { EditorView, VSBrowser, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// Real command-driven E2E for "CloudCostTree: Generate IAM Policy" on the
// PRO tier — ARN scoping (base generation with Resource:"*" is Free, ARN
// scoping is the Roots upgrade). generateIAMPolicy.test.ts (Free suite)
// already pins the Free-tier output (single statement, Resource "*")
// byte-identical; this spec exists to actually exercise the Roots half
// end-to-end through the real extension command, not just pkg/iam's own
// unit tests, per the explicit instruction to make ARN-scoping locally
// exercisable outside `go test`.
//
// Reuses generateIAMPolicy.test.ts's own iam-demo.tf fixture (read-only,
// safe to share): aws_s3_bucket's `bucket` is a literal name (S3 ARNs omit
// both region and account, so this alone doesn't prove --account-id/
// --region reached the CLI) and aws_iam_role's `name` is a literal name too
// (IAM ARNs omit region but DO carry the account segment) — the second
// resource is what actually proves cloudcosttree.iamAccountId reached the
// generated policy, not just that scoping happened at all. Run separately
// via `npm run test:e2e:pro` with cloudcosttree.binaryPath pointed at a
// Roots-activated devtest binary and cloudcosttree.iamAccountId/iamRegion set
// (settings.pro.json) — see generateFilePro.test.ts's own comment for the
// HOME/devtest-cert setup this needs.
describe("CloudCostTree — Generate IAM Policy (standalone command) on Roots", function () {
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

  it("scopes Resource to real per-instance ARNs instead of a bare wildcard", async () => {
    const workbench = new Workbench();
    await workbench.executeCommand("CloudCostTree: Generate IAM Policy");
    await browser.driver.sleep(3000);

    expect(fs.existsSync(outputFile), `expected ${outputFile} to exist`).to.be.true;
    const policy = JSON.parse(fs.readFileSync(outputFile, "utf8"));
    expect(policy.Version).to.equal("2012-10-17");

    // aws_s3_bucket and aws_iam_role scope to genuinely different ARNs, so
    // on Roots they land in separate statements — unlike the Free-tier
    // single-statement "*" output generateIAMPolicy.test.ts pins.
    expect(policy.Statement.length).to.be.greaterThan(1, `expected multiple scoped statements, got ${JSON.stringify(policy.Statement)}`);

    const allResources: string[] = policy.Statement.flatMap((s: { Resource: string | string[] }) =>
      Array.isArray(s.Resource) ? s.Resource : [s.Resource]
    );

    // Never the bare, unscoped wildcard — that would mean Roots fell back to
    // the Free shape.
    expect(allResources).to.not.include("*");

    // S3's own ARN format has no account/region segment at all, so this
    // alone would pass even if --account-id/--region never reached the
    // CLI — included as the "did scoping happen" half of the assertion.
    expect(allResources).to.include("arn:aws:s3:::iam-e2e-demo-assets");

    // IAM role ARNs DO carry an account segment — this is what actually
    // proves cloudcosttree.iamAccountId (settings.pro.json) reached the
    // generated policy, not just that per-type scoping happened.
    expect(allResources).to.include("arn:aws:iam::111122223333:role/iam-e2e-demo-lambda-exec");

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    expect(titles.some((t) => t.includes("iam-demo_cct-iam-policy.json")), `expected the generated policy to open in an editor, got: ${titles}`).to.be
      .true;
  });
});
