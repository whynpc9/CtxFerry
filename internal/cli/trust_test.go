package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/whynpc9/CtxFerry/internal/app"
)

func TestSelectLeaseRequiresExplicitConfirmation(t *testing.T) {
	now := time.Now()
	recent := app.PendingLease{Token: "recent", RequestedAt: now.Format(time.RFC3339Nano)}
	older := app.PendingLease{Token: "older", RequestedAt: now.Add(-time.Minute).Format(time.RFC3339Nano)}
	expired := app.PendingLease{Token: "expired", RequestedAt: now.Add(-11 * time.Minute).Format(time.RFC3339Nano)}
	for _, tc := range []struct {
		input  string
		leases []app.PendingLease
		want   string
	}{
		{"\n", []app.PendingLease{recent}, ""},
		{"y\n", []app.PendingLease{recent, expired}, "recent"},
		{"2\n", []app.PendingLease{recent, older}, ""},
		{"2\nyes\n", []app.PendingLease{recent, older}, "older"},
	} {
		var w strings.Builder
		got, err := selectLease(strings.NewReader(tc.input), &w, tc.leases, 0)
		if got.Token != tc.want || (err == nil) != (tc.want != "") || !strings.Contains(w.String(), "[y/N]") || strings.Contains(w.String(), "expired") {
			t.Fatal(got, err, w.String())
		}
	}
}
