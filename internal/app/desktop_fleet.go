package app

import (
	"context"
	"database/sql"
	"os"
	"runtime"
	"slices"
	"strings"
)

// DesktopFleet is one Project's Resources with their effective endpoints on
// this device, and the selected Resource in detail.
type DesktopFleet struct {
	Resources []DesktopResource
	Selected  *ResourceDetail
	Device    Device
	// Kind is WSL inside Windows Subsystem for Linux.
	Kind string
}

type DesktopResource struct {
	Resource
	Parent   string
	Endpoint ResourceEndpoint
	Override string
}

// DesktopFleetView reads the Project's Resources without probing anything:
// whether an endpoint is reachable is the network's concern.
func (a App) DesktopFleetView(ctx context.Context, project, resourceID string) (DesktopFleet, error) {
	var out DesktopFleet
	db, p, err := a.openProjectReadOnly(ctx, project)
	if err != nil {
		return out, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	resources, err := projectResources(ctx, tx, p.ID)
	if err != nil {
		return out, err
	}
	if out.Device, err = readDevice(ctx, tx); err != nil {
		return out, err
	}
	out.Kind = localDesktopEnvironment()
	for _, r := range resources {
		v, err := viewResource(ctx, tx, out.Device.ID, resources, r)
		if err != nil {
			return out, err
		}
		entry := DesktopResource{Resource: r, Endpoint: v.endpoint, Override: v.override}
		if v.parent != nil {
			entry.Parent = v.parent.Identity
		}
		out.Resources = append(out.Resources, entry)
	}
	if resourceID == "" && len(resources) > 0 {
		resourceID = resources[0].ID
	}
	if slices.ContainsFunc(resources, func(r Resource) bool { return r.ID == resourceID }) {
		detail, err := resourceDetail(ctx, tx, p.ID, "", resourceID)
		if err != nil {
			return out, err
		}
		out.Selected = &detail
	}
	return out, tx.Commit()
}

// SetDesktopResourceOverride sets or clears this device's endpoint override.
func (a App) SetDesktopResourceOverride(ctx context.Context, project, resourceID, endpoint string, clearOverride bool) (ResourceDetail, error) {
	return a.SetResourceOverride(ctx, project, a.DataDir, resourceID, endpoint, clearOverride)
}

func localDesktopEnvironment() string {
	if runtime.GOOS == "linux" {
		release, _ := os.ReadFile("/proc/sys/kernel/osrelease")
		if strings.Contains(strings.ToLower(string(release)), "microsoft") {
			return "WSL"
		}
	}
	return ""
}
