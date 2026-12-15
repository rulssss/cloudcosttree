import * as path from "path";
import { By, EditorView, VSBrowser, WebView, Workbench } from "vscode-extension-tester";
import { expect } from "chai";

// "CloudCostTree: Open Saved Organization Report", end to end: with a saved
// org-report.json open in the editor (what the weekly workflow uploads),
// the command shows it in the panel as is, with its month-over-month trend
// and billed-vs-estimate sections. Nothing is estimated and the CLI is not
// run, so this works on any plan. The fixture is test/fixtures/
// org-report-v2.json (see test/orgReport.test.ts for where it comes from).
describe("CloudCostTree — Open Saved Organization Report", function () {
  this.timeout(120000);

  const jsonFile = path.join(__dirname, "..", "test-e2e", "fixtures", "org-saved", "org-report.json");
  let browser: VSBrowser;

  before(async () => {
    browser = VSBrowser.instance;
    await browser.openResources(jsonFile);
    await browser.driver.sleep(3000);
  });

  after(async () => {
    await new EditorView().closeAllEditors();
  });

  it("shows the trend and billed vs estimate from the file", async () => {
    await new Workbench().executeCommand("CloudCostTree: Open Saved Organization Report");
    await browser.driver.sleep(4000);

    const editorView = new EditorView();
    const titles = await editorView.getOpenEditorTitles();
    const title = titles.find((t) => t.includes("Org report (org-saved/org-report.json)"));
    expect(title, `expected the saved org report tab, got: ${titles}`).to.not.be.undefined;
    await editorView.openEditor(title!);

    const view = new WebView();
    await view.switchToFrame();
    let text = "";
    let buttons: string[] = [];
    try {
      text = await (await view.findWebElement(By.css("body"))).getText();
      buttons = await Promise.all((await view.findWebElements(By.css(".cct-actions button"))).map((b) => b.getText()));
    } finally {
      await view.switchBack();
    }

    for (const want of [
      "Acme platform",
      "Month over month",
      "Change vs Nov 2026: +$985.39 (+44.8%), incomplete",
      "By team, vs Nov 2026",
      "Billed vs estimate",
      "billed less than estimated",
      "no spend seen: none, or not visible to these credentials",
      "Opened from",
    ]) {
      // Section titles are upper-cased by CSS, and getText() returns the
      // text as shown.
      expect(text.toLowerCase(), `saved org view should show "${want}"`).to.include(want.toLowerCase());
    }
    expect(buttons, "a saved report has only Open HTML report").to.deep.equal(["Open HTML report"]);

    for (const n of await new Workbench().getNotifications()) {
      const message = await n.getMessage();
      expect(message.toLowerCase(), `unexpected notification: ${message}`).to.not.match(/could not|failed/);
      await n.dismiss();
    }
  });
});
