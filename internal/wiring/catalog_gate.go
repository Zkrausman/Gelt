package wiring

import "gelt/internal/catalog"

// CatalogGate reports synthetic eligibility and refusal codes without
// changing strategy state, allocating funds or authorizing orders.
func CatalogGate(q catalog.EligibilityQuery) catalog.AssetEligibility {
	return catalog.CheckAssetEligibility(q)
}
