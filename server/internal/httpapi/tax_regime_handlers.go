package httpapi

import (
	"net/http"
	"strings"

	"github.com/sewio/sewio/internal/identity"
)

var taxRegimes = map[string]struct {
	Label      string
	Note       string
	Components []string
}{
	"india_gst":    {Label: "GST", Note: "CGST/SGST for intra-state and IGST for inter-state supply.", Components: []string{"CGST", "SGST", "IGST"}},
	"uae_vat":      {Label: "VAT", Note: "United Arab Emirates VAT at the configured line rate.", Components: []string{"VAT"}},
	"uk_vat":       {Label: "VAT", Note: "United Kingdom VAT at the configured line rate.", Components: []string{"VAT"}},
	"eu_vat":       {Label: "VAT", Note: "European Union VAT at the configured line rate.", Components: []string{"VAT"}},
	"us_sales_tax": {Label: "Sales tax", Note: "US state and local sales tax at the configured line rate.", Components: []string{"Sales tax"}},
	"no_tax":       {Label: "Tax", Note: "Tax is disabled for this workspace.", Components: []string{}},
}

func validTaxRegime(regime string) bool {
	_, ok := taxRegimes[regime]
	return ok
}

func taxRegimeLabel(regime string) string {
	if info, ok := taxRegimes[regime]; ok {
		return info.Label
	}
	return "GST"
}

func (a *API) handleTaxProfile(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !requireTenant(w, r, p) {
		return
	}
	regime := strings.ToLower(strings.TrimSpace(a.tenantPreferenceString(r, p.ActiveTenant.ID, "tax.regime")))
	if regime == "" || !validTaxRegime(regime) {
		regime = "india_gst"
	}
	info := taxRegimes[regime]
	writeData(w, http.StatusOK, map[string]any{
		"regime": regime, "label": info.Label, "note": info.Note, "components": info.Components,
		"currency": p.ActiveTenant.Currency,
	}, nil)
}
