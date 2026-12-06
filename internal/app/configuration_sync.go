package app

import (
	"context"
	"database/sql"
	"strings"
)

// validConfigurationScope checks a configuration record's identity against
// its scope: the workspace, a tag, or a Project (optionally a Profile).
func validConfigurationScope(id, workspace string, scope Scope, v configuration) bool {
	providers := false
	for key := range v.Values {
		providers = providers || strings.HasPrefix(key, "provider.")
	}
	switch scope.Kind {
	case "workspace":
		return scope.ID == workspace && v.Profile == "" && v.Tag == "" && id == configID(workspace, scope, "")
	case "tag":
		return v.Tag == scope.ID && tagToken.MatchString(scope.ID) && v.Profile == "" && !providers && id == configID(workspace, scope, "")
	case "project":
		return validUUID(scope.ID) && v.Tag == "" && !providers && id == configID(workspace, scope, v.Profile)
	}
	return false
}

type configurationExport struct {
	id    string
	scope Scope
	value configuration
}

func exportConfigurations(ctx context.Context, c *sql.Conn, workspace string, projects map[string]bool) ([]configurationExport, error) {
	rows, err := c.QueryContext(ctx, "SELECT id,project_id,payload FROM configurations ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var configs []configurationExport
	for rows.Next() {
		var id, raw string
		var project sql.NullString
		if err := rows.Scan(&id, &project, &raw); err != nil {
			return nil, err
		}
		value, err := decodeConfiguration([]byte(raw), false)
		if err != nil {
			return nil, err
		}
		scope := Scope{"workspace", workspace}
		if value.Tag != "" {
			scope = Scope{"tag", value.Tag}
		}
		if project.Valid {
			scope = Scope{"project", project.String}
			if !projects[scope.ID] {
				return nil, Fail("invalid-reference", "shared configuration is missing its Project")
			}
		}
		if !validConfigurationScope(id, workspace, scope, value) {
			return nil, Fail("invalid-reference", "shared configuration has an invalid identity or scope")
		}
		configs = append(configs, configurationExport{id, scope, value})
	}
	return configs, rows.Err()
}
