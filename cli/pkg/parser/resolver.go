package parser

import (
	"errors"
	"strings"

	"github.com/rulssss/cloudcosttree/cli/pkg/cost"
	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

// PriceLookup resolves hourly rates from a local price catalog.
type PriceLookup interface {
	HourlyRate(resource model.Resource) (float64, error)
	SupportedEC2InstanceTypes() []string
}

// ResolveInfrastructure normalizes resource specs and verifies each one can be priced.
// Any change in instance_type or size_gb in the config file is picked up on the next run.
func ResolveInfrastructure(infra model.Infrastructure, catalog PriceLookup) (model.Infrastructure, error) {
	resolved := normalizeInfrastructure(infra)

	for _, resource := range resolved.Resources {
		if err := resolveResource(resource, catalog); err != nil {
			return model.Infrastructure{}, err
		}
	}

	return resolved, nil
}

func resolveResource(resource model.Resource, catalog PriceLookup) error {
	// An ErrUnpriced miss (e.g. an instance type AWS doesn't sell in this
	// pricing region) isn't a malformed spec — leave it for Calculator.
	// Estimate to price this one resource as "not available" rather than
	// aborting the whole run here.
	if _, err := catalog.HourlyRate(resource); err != nil && !errors.Is(err, cost.ErrUnpriced) {
		return enrichPricingError(resource, catalog, err)
	}

	for _, child := range resource.Children {
		if err := resolveResource(child, catalog); err != nil {
			return err
		}
	}

	return nil
}

func enrichPricingError(resource model.Resource, catalog PriceLookup, err error) error {
	switch resource.Type {
	case "ec2":
		return i18n.Errorf(
			"resource %q (%s): %w; supported instance types: %s",
			resource.Name,
			resource.InstanceType,
			err,
			strings.Join(catalog.SupportedEC2InstanceTypes(), ", "),
		)
	case "ebs":
		return i18n.Errorf("resource %q (ebs %s %dGB): %w", resource.Name, resource.VolumeType, resource.SizeGB, err)
	default:
		return i18n.Errorf("resource %q: %w", resource.Name, err)
	}
}
