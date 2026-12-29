package app

import (
	"errors"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
	"github.com/rulssss/cloudcosttree/cli/pkg/parser"
)

// A Terraform/OpenTofu plan JSON (`terraform show -json <planfile>`) holds
// both sides of a change: prior_state, what is deployed, and
// planned_values, what applying leaves behind. So "ci diff plan.json" and
// "ci comment <platform> plan.json" compare the two without a second file:
// the setup of Atlantis ($SHOWFILE), Spacelift and any CI step that already
// planned with its own credentials.

// diffSide is one priced side of a ci diff.
type diffSide struct {
	infra     model.Infrastructure
	breakdown cost.Breakdown
}

// loadCIDiffSides loads and prices the baseline and current sides of
// "ci diff" / "ci comment" in diff mode. With cfg.planBaseline the baseline
// is the prior state of the plan at cfg.currentPath. A plan side with
// nothing priceable (a first apply's empty prior state, a plan that
// destroys everything, a plan with no priced resources at all) is $0
// instead of an error.
func loadCIDiffSides(cfg cliConfig) (base, cur diffSide, baseLabel string, err error) {
	baseLabel = cfg.baselinePath
	if cfg.planBaseline {
		if !parser.IsTerraformPlanJSON(cfg.currentPath) {
			return diffSide{}, diffSide{}, "", i18n.Errorf("%s is not a Terraform/OpenTofu plan JSON: comparing a single file needs the JSON that `terraform show -json <planfile>` prints (it holds the state before the change); for any other file, give a baseline too", cfg.currentPath)
		}
		baseLabel = cfg.currentPath + " (prior state)"
	}

	cur, curEmpty, err := loadDiffSide(cfg, cfg.currentPath, false, cfg.planBaseline)
	if err != nil {
		return diffSide{}, diffSide{}, "", i18n.Errorf("could not compute current: %w", err)
	}
	base, baseEmpty, err := loadDiffSide(cfg, cfg.baselinePath, cfg.planBaseline, cfg.planBaseline)
	if err != nil {
		return diffSide{}, diffSide{}, "", i18n.Errorf("could not compute baseline: %w", err)
	}
	if curEmpty && baseEmpty {
		// Nothing priceable on either side (only non-AWS providers, or
		// only free or unsupported types): $0 -> $0, not an error, so a
		// workflow run on every project (Atlantis' "id: /.*/") doesn't fail
		// the plans that have no cost.
		cur.infra.Provider, base.infra.Provider = "aws", "aws"
		return base, cur, baseLabel, nil
	}
	// An empty side borrows the other side's provider for the report header.
	if curEmpty {
		cur.infra.Provider = base.infra.Provider
	}
	if baseEmpty {
		base.infra.Provider = cur.infra.Provider
	}
	return base, cur, baseLabel, nil
}

// loadDiffSide prices one side. prior loads the prior state of the plan at
// cfg.currentPath; allowEmpty turns "nothing priceable" into an empty $0
// side (reported as empty).
func loadDiffSide(cfg cliConfig, path string, prior, allowEmpty bool) (diffSide, bool, error) {
	var infra model.Infrastructure
	var err error
	if prior {
		infra, err = parser.LoadTerraformPlanBaseline(cfg.currentPath)
	} else {
		infra, err = parser.LoadInfrastructure(path, cfg.paramsPath)
	}
	if allowEmpty && errors.Is(err, parser.ErrNoSupportedResources) {
		return diffSide{infra: model.Infrastructure{Name: "terraform"}}, true, nil
	}
	if err != nil {
		return diffSide{}, false, i18n.Errorf("could not read the configuration: %w", err)
	}
	printCredentialFallbackNotices()
	infra, breakdown, err := estimateLoaded(infra, cfg.pricesPath, cfg.usagePath, cfg.priceOverridesPath, nil)
	if err != nil {
		return diffSide{}, false, err
	}
	return diffSide{infra: infra, breakdown: breakdown}, false, nil
}
