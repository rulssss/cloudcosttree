package pricing

import (
	"encoding/json"
	"testing"
)

// sampleReservedPriceListItem mirrors one real bulk-file product+terms entry
// (already joined the way bulkFile.rawProductFor assembles one) for an EC2
// instance sold with three Reserved Instance payment options (No Upfront/
// Partial Upfront/All Upfront) at 1yr, standard offering class, plus its
// OnDemand term — the shape rawProductToReservedProduct must filter down to
// exactly the "1yr"/"standard"/"No Upfront" term's single "Hrs" price
// dimension.
const sampleReservedPriceListItem = `{
  "product": {
    "productFamily": "Compute Instance",
    "attributes": {
      "instanceType": "t3.medium",
      "regionCode": "us-east-1"
    }
  },
  "terms": {
    "OnDemand": {
      "SKU.ODTERM": {
        "priceDimensions": {
          "SKU.ODTERM.DIM": {
            "unit": "Hrs",
            "beginRange": "0",
            "endRange": "Inf",
            "pricePerUnit": {"USD": "0.0416000000"}
          }
        }
      }
    },
    "Reserved": {
      "SKU.NOUPFRONT": {
        "termAttributes": {
          "LeaseContractLength": "1yr",
          "OfferingClass": "standard",
          "PurchaseOption": "No Upfront"
        },
        "priceDimensions": {
          "SKU.NOUPFRONT.DIM": {
            "unit": "Hrs",
            "pricePerUnit": {"USD": "0.0290000000"}
          }
        }
      },
      "SKU.PARTIALUPFRONT": {
        "termAttributes": {
          "LeaseContractLength": "1yr",
          "OfferingClass": "standard",
          "PurchaseOption": "Partial Upfront"
        },
        "priceDimensions": {
          "SKU.PARTIALUPFRONT.RECURRING": {
            "unit": "Hrs",
            "pricePerUnit": {"USD": "0.0170000000"}
          },
          "SKU.PARTIALUPFRONT.QUANTITY": {
            "unit": "Quantity",
            "pricePerUnit": {"USD": "125.0000000000"}
          }
        }
      },
      "SKU.CONVERTIBLE": {
        "termAttributes": {
          "LeaseContractLength": "1yr",
          "OfferingClass": "convertible",
          "PurchaseOption": "No Upfront"
        },
        "priceDimensions": {
          "SKU.CONVERTIBLE.DIM": {
            "unit": "Hrs",
            "pricePerUnit": {"USD": "0.0330000000"}
          }
        }
      }
    }
  }
}`

func decodeSampleReservedPriceListItem(t *testing.T) rawProduct {
	t.Helper()
	var rp rawProduct
	if err := json.Unmarshal([]byte(sampleReservedPriceListItem), &rp); err != nil {
		t.Fatalf("decode sampleReservedPriceListItem: %v", err)
	}
	return rp
}

func TestRawProductToReservedProductMatchesExactTerm(t *testing.T) {
	rp := decodeSampleReservedPriceListItem(t)
	p, ok := rawProductToReservedProduct(rp, "1yr", "standard", "No Upfront")
	if !ok {
		t.Fatal("expected a matching Reserved term")
	}
	price, ok := cheapestTierDimension(p)
	if !ok {
		t.Fatal("expected a priced dimension")
	}
	if price != 0.029 {
		t.Errorf("price = %v, want 0.029 (the No Upfront/standard/1yr term, not Partial Upfront or convertible)", price)
	}
}

func TestRawProductToReservedProductNoMatchingTerm(t *testing.T) {
	rp := decodeSampleReservedPriceListItem(t)
	// 3yr isn't offered in the fixture at all.
	if _, ok := rawProductToReservedProduct(rp, "3yr", "standard", "No Upfront"); ok {
		t.Fatal("rawProductToReservedProduct() = ok, want false for a term the fixture doesn't offer")
	}
}

func TestRawProductToReservedProductIgnoresQuantityDimension(t *testing.T) {
	// The Partial Upfront term has a "Quantity" (upfront fee) dimension
	// alongside its "Hrs" one; rawProductToReservedProduct must only ever
	// surface the "Hrs" dimension, never the upfront lump sum.
	rp := decodeSampleReservedPriceListItem(t)
	p, ok := rawProductToReservedProduct(rp, "1yr", "standard", "Partial Upfront")
	if !ok {
		t.Fatal("expected a matching Reserved term")
	}
	for _, d := range p.Dimensions {
		if d.Unit != "Hrs" {
			t.Errorf("unexpected non-Hrs dimension leaked through: unit=%q usd=%v", d.Unit, d.USD)
		}
	}
}

func TestRawProductToProductUsesOnDemandTerm(t *testing.T) {
	rp := decodeSampleReservedPriceListItem(t)
	p, ok := rawProductToProduct(rp)
	if !ok {
		t.Fatal("expected an OnDemand-priced product")
	}
	price, ok := firstPrice([]product{p})
	if !ok {
		t.Fatal("expected a priced dimension")
	}
	if price != 0.0416 {
		t.Errorf("price = %v, want 0.0416 (the OnDemand rate)", price)
	}
}
