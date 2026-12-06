package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"runtime"
	"slices"

	"github.com/whynpc9/CtxFerry/internal/store"
)

const deviceKind = "device"

// capabilityTag is a Device or Resource capability tag: a lowercase slug, or
// an <os>/<arch> pair such as darwin/arm64.
var capabilityTag = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*(/[a-z0-9]+(-[a-z0-9]+)*)?$`)

func validCapabilityTags(tags []string) bool {
	if len(tags) > 32 {
		return false
	}
	for i, tag := range tags {
		if len(tag) > 63 || !capabilityTag.MatchString(tag) || slices.Contains(tags[:i], tag) {
			return false
		}
	}
	return true
}

// DeviceSummary is the synced, path-free description of one device.
type DeviceSummary struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	OS        string   `json:"os"`
	Arch      string   `json:"arch"`
	Tags      []string `json:"tags"`
	UpdatedAt string   `json:"updatedAt"`
}

// implicitTags are the tags every device exposes for its platform.
func implicitTags(os, arch string) []string {
	return []string{os, os + "/" + arch}
}

// DeviceTags returns a device's implicit and explicit tags, sorted.
func DeviceTags(d Device) []string {
	tags := append(implicitTags(d.OS, d.Arch), d.Tags...)
	slices.Sort(tags)
	return slices.Compact(tags)
}

// currentDeviceTags is the tag set of the device this process runs on.
func currentDeviceTags(d Device) []string {
	d.OS, d.Arch = runtime.GOOS, runtime.GOARCH
	return DeviceTags(d)
}

// DeviceList is this device and the peers the workspace knows about.
type DeviceList struct {
	Device  Device          `json:"device"`
	Tags    []string        `json:"tags"`
	Devices []DeviceSummary `json:"devices"`
}

// ChangeDeviceTags adds or removes explicit capability tags on this device.
// The tags are published with the device summary so peers can see them.
func (a App) ChangeDeviceTags(ctx context.Context, add, remove []string) (DeviceList, error) {
	var out DeviceList
	if !validCapabilityTags(add) || !validCapabilityTags(remove) {
		return out, Fail("invalid-tag", "tags must be lowercase slugs or os/arch pairs of at most 63 characters")
	}
	release, err := a.syncOwner(ctx)
	if err != nil {
		return out, err
	}
	defer release()
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		d, err := readDevice(ctx, c)
		if err != nil {
			return false, err
		}
		tags := slices.Clone(d.Tags)
		for _, tag := range add {
			if !slices.Contains(tags, tag) {
				tags = append(tags, tag)
			}
		}
		tags = slices.DeleteFunc(tags, func(t string) bool { return slices.Contains(remove, t) })
		slices.Sort(tags)
		if !validCapabilityTags(tags) {
			return false, Fail("invalid-tag", "a device has at most 32 explicit tags")
		}
		if slices.Equal(tags, d.Tags) {
			return false, nil
		}
		raw, _ := json.Marshal(tags)
		if _, err := c.ExecContext(ctx, "UPDATE device SET tags=? WHERE singleton=1", string(raw)); err != nil {
			return false, err
		}
		d.Tags = tags
		return true, saveDeviceSummary(ctx, c, d)
	})
	if err != nil {
		return out, err
	}
	return a.ListDevices(ctx)
}

// saveDeviceSummary refreshes this device's own published summary.
func saveDeviceSummary(ctx context.Context, c *sql.Conn, d Device) error {
	tags := d.Tags
	if tags == nil {
		tags = []string{}
	}
	raw, _ := json.Marshal(tags)
	_, err := c.ExecContext(ctx, `INSERT INTO devices VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET
		name=excluded.name,os=excluded.os,arch=excluded.arch,tags=excluded.tags,updated_at=excluded.updated_at`,
		d.ID, d.Name, d.OS, d.Arch, string(raw), now())
	return err
}

func (a App) ListDevices(ctx context.Context) (DeviceList, error) {
	out := DeviceList{Devices: []DeviceSummary{}}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	if out.Device, err = readDevice(ctx, db); err != nil {
		return out, err
	}
	out.Tags = currentDeviceTags(out.Device)
	out.Devices, err = readDeviceSummaries(ctx, db)
	return out, err
}

func readDeviceSummaries(ctx context.Context, q projectReader) ([]DeviceSummary, error) {
	rows, err := q.QueryContext(ctx, "SELECT id,name,os,arch,tags,updated_at FROM devices WHERE "+live("devices.id")+" ORDER BY name,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeviceSummary{}
	for rows.Next() {
		var d DeviceSummary
		var tags string
		if err := rows.Scan(&d.ID, &d.Name, &d.OS, &d.Arch, &tags, &d.UpdatedAt); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(tags), &d.Tags) != nil || d.Tags == nil {
			d.Tags = []string{}
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func validDeviceSummary(d DeviceSummary) bool {
	return validUUID(d.ID) && plainText(d.Name, 255) && resourceToken.MatchString(d.OS) && resourceToken.MatchString(d.Arch) &&
		d.Tags != nil && validCapabilityTags(d.Tags) && validTimestamp(d.UpdatedAt)
}
