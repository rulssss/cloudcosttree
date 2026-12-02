// costLensMatching.ts's pure logic covered in isolation (no "vscode"
// import there, same reasoning as jsonUtil.test.ts) -- this is where a
// real bug in the inline CodeLens would actually live; the VS Code-facing
// CostLensProvider class itself is thin glue on top.
import { describe, expect, it } from "vitest";
import { matchCostLabel, parseResourceBlocks } from "../src/costLensMatching";
import { AnalysisResult, ResourceCostNode } from "../src/types";

describe("parseResourceBlocks", () => {
  it("finds every resource block and its line number", () => {
    const text = [
      'resource "aws_instance" "web" {',
      '  instance_type = "t3.micro"',
      "}",
      "",
      'resource "aws_ebs_volume" "data" {',
      "  size = 100",
      "}",
    ].join("\n");

    expect(parseResourceBlocks(text)).toEqual([
      { terraformType: "aws_instance", terraformName: "web", line: 0 },
      { terraformType: "aws_ebs_volume", terraformName: "data", line: 4 },
    ]);
  });

  it("matches regardless of leading indentation", () => {
    const text = '  resource "aws_s3_bucket" "assets" {\n}';
    expect(parseResourceBlocks(text)).toEqual([{ terraformType: "aws_s3_bucket", terraformName: "assets", line: 0 }]);
  });

  it("is unaffected by a count/for_each attribute on a later line", () => {
    const text = ['resource "aws_instance" "web" {', "  count = 3", '  instance_type = "t3.micro"', "}"].join("\n");
    expect(parseResourceBlocks(text)).toEqual([{ terraformType: "aws_instance", terraformName: "web", line: 0 }]);
  });

  it("returns nothing for text with no resource blocks", () => {
    expect(parseResourceBlocks('provider "aws" {\n  region = "us-east-1"\n}')).toEqual([]);
  });
});

function node(overrides: Partial<ResourceCostNode>): ResourceCostNode {
  return {
    type: "ec2",
    name: "web",
    hourly_usd: 0,
    weekly_usd: 0,
    monthly_usd: 0,
    free: false,
    ...overrides,
  };
}

function result(resources: ResourceCostNode[]): AnalysisResult {
  return {
    title: "t",
    generated_at: "now",
    provider: "aws",
    environment: "terraform",
    source_file: "main.tf",
    total_resources: resources.length,
    billable_resources: resources.length,
    monthly_usd: resources.reduce((sum, r) => sum + r.monthly_usd, 0),
    daily_usd: 0,
    hourly_usd: 0,
    resources,
    cost_distribution: [],
    score: { numeric: 100, grade: "A" },
    tier: "free",
    with_usage: false,
  };
}

describe("matchCostLabel", () => {
  it("shows a placeholder when no analysis has run yet", () => {
    expect(matchCostLabel("aws_instance", "web", undefined)).toBe("💰 Analyze cost");
  });

  it("shows a placeholder when the block has no matching resource in the last result", () => {
    const r = result([node({ address: "aws_instance.other" })]);
    expect(matchCostLabel("aws_instance", "web", r)).toBe("💰 Analyze cost");
  });

  it("shows the real monthly figure for an exact address match", () => {
    const r = result([node({ address: "aws_instance.web", monthly_usd: 67.74 })]);
    expect(matchCostLabel("aws_instance", "web", r)).toBe("💰 $67.74/mo");
  });

  it("sums a merged count/for_each block into one labeled total", () => {
    const r = result([node({ address: "aws_instance.web[0]", monthly_usd: 22.78, merged_count: 3 })]);
    expect(matchCostLabel("aws_instance", "web", r)).toBe("💰 $22.78/mo ×3");
  });

  it("shows [Not available] for a resource with no declared usage volume", () => {
    const r = result([node({ address: "aws_datasync_task.xfer", monthly_usd: 0, not_available: true })]);
    expect(matchCostLabel("aws_datasync_task", "xfer", r)).toBe("💰 [Not available]");
  });

  it("shows (free) for a genuinely $0 resource", () => {
    const r = result([node({ address: "aws_security_group.web", monthly_usd: 0, free: true })]);
    expect(matchCostLabel("aws_security_group", "web", r)).toBe("💰 (free)");
  });

  it("matches a resource the CLI nested under a display parent (VPC networking children)", () => {
    const r = result([
      node({
        address: "aws_vpc.main",
        monthly_usd: 36.5,
        children: [
          node({ address: "aws_nat_gateway.main", monthly_usd: 32.85 }),
          node({ address: "aws_eip.nat", monthly_usd: 3.65 }),
          node({ address: "aws_subnet.public", monthly_usd: 0, free: true }),
        ],
      }),
    ]);
    expect(matchCostLabel("aws_nat_gateway", "main", r)).toBe("💰 $32.85/mo");
    expect(matchCostLabel("aws_eip", "nat", r)).toBe("💰 $3.65/mo");
    expect(matchCostLabel("aws_subnet", "public", r)).toBe("💰 (free)");
  });
});
