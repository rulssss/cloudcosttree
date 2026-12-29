import { tr } from "./l10n";
import { AnalysisResult, ResourceCostNode } from "./types";

// Pure matching/formatting logic behind the inline cost CodeLens (see
// costLensProvider.ts) -- kept free of any "vscode" import, the same way
// jsonUtil.ts is, so it's testable under plain vitest with no extension
// host mocking needed.

const RESOURCE_BLOCK = /^\s*resource\s+"([^"]+)"\s+"([^"]+)"\s*\{/;

export interface ResourceBlock {
  terraformType: string;
  terraformName: string;
  line: number;
}

// parseResourceBlocks scans raw .tf text for every `resource "type" "name" {`
// line.
export function parseResourceBlocks(text: string): ResourceBlock[] {
  const blocks: ResourceBlock[] = [];
  const lines = text.split("\n");
  for (let i = 0; i < lines.length; i++) {
    const match = RESOURCE_BLOCK.exec(lines[i]);
    if (match) {
      blocks.push({ terraformType: match[1], terraformName: match[2], line: i });
    }
  }
  return blocks;
}

function usd(value: number): string {
  return `$${value.toFixed(2)}`;
}

// findMatch locates the one ResourceCostNode for a given HCL block. It
// recurses into `children`: the CLI groups some resources that DO have
// their own `resource "type" "name" {` block under a display parent in
// the cost tree -- a VPC's networking children (subnets, route tables,
// IGW, NAT Gateway, EIP, security groups) hang off the `aws_vpc` node,
// yet each has a real HCL block a lens sits on. A nested node that has no
// HCL block of its own (e.g. an EC2's implicit root EBS volume) simply
// never matches a parsed block, so recursing is harmless there. address
// carries the real Terraform address regardless of the JSON's own
// normalized `type` (e.g. "ec2" for an `aws_instance` block) -- always
// match on address, never on `type`. A count/for_each block is already
// merged into a single node by the CLI (merged_count > 1, address keeps
// its first instance's "[0]" suffix, and monthly_usd is already the
// summed total -- confirmed against a real `count = 3` fixture), so no
// summing across multiple entries is needed here.
function findMatch(terraformType: string, terraformName: string, result: AnalysisResult): ResourceCostNode | undefined {
  const wantExact = `${terraformType}.${terraformName}`;
  const wantIndexed = `${wantExact}[`;
  const matches = (r: ResourceCostNode): boolean =>
    r.address === wantExact || (r.address?.startsWith(wantIndexed) ?? false);

  const search = (nodes: ResourceCostNode[]): ResourceCostNode | undefined => {
    for (const n of nodes) {
      if (matches(n)) return n;
      const inChild = n.children ? search(n.children) : undefined;
      if (inChild) return inChild;
    }
    return undefined;
  };

  return search(result.resources);
}

// matchCostLabel is the CodeLens's display-string decision: given a parsed
// block and the last cached analysis (if any), what should the lens say.
// Mirrors media/main.ts's own notAvailable/priced/free wording so the
// panel and the inline lens never disagree on how to describe the same
// resource.
export function matchCostLabel(terraformType: string, terraformName: string, result: AnalysisResult | undefined): string {
  if (!result) return `💰 ${tr("Analyze cost")}`;

  const node = findMatch(terraformType, terraformName, result);
  if (!node) return `💰 ${tr("Analyze cost")}`;

  const suffix = node.merged_count && node.merged_count > 1 ? ` ×${node.merged_count}` : "";
  if (node.not_available) return `💰 ${tr("[Not available]")}${suffix}`;
  if (node.monthly_usd > 0) return `💰 ${tr("{0}/mo", usd(node.monthly_usd))}${suffix}`;
  return `💰 ${tr("(free)")}${suffix}`;
}
