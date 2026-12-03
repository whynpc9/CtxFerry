package app

import (
	"strings"
	"testing"
)

// Bootstrap recognizes its own Skill by this marker; keep it when editing skill_entry.md.
func TestEntrySkillCarriesMarker(t *testing.T) {
	if !strings.HasPrefix(entrySkill, "---\nname: "+entrySkillName+"\n") || !strings.Contains(entrySkill, entryMarker) {
		t.Fatal("skill_entry.md lost its name or bootstrap marker")
	}
}
