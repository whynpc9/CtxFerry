package app

import "testing"

func TestRelativeProbeNeedsACheckoutRoot(t *testing.T) {
	for _, endpoint := range []string{"file://fixtures/db.sqlite", "unix://run/app.sock"} {
		detail := ResourceDetail{Route: ResourceRoute{Status: "resolved", Endpoint: endpoint}}
		if _, _, _, err := resourceProbeScope(detail, ""); Classify(err).Code != "checkout-not-found" {
			t.Errorf("%s without a root: %v", endpoint, err)
		}
		if scope, _, _, err := resourceProbeScope(detail, "/repo"); err != nil || scope.Target[0] != '/' {
			t.Errorf("%s with a root: %+v %v", endpoint, scope, err)
		}
	}
}
