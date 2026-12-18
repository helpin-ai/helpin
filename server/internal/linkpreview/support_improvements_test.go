package linkpreview

import (
	"reflect"
	"testing"
)

func TestImprovementLinkOnlyPreviewsSupportInbox(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000033"
	inbox := Resolve("/w/demo/support", "")
	for _, query := range []string{
		"", "view=following", "view=ignored", "replay=1", "item=" + id, "item=%zz",
		"task=TEAM-1", "run=" + id, "ask_chat=" + id, "team_inbox=" + id,
	} {
		target := Resolve("/w/demo/support/improvements", query)
		if !reflect.DeepEqual(target, inbox) {
			t.Fatalf("unexpected improvement identity for %q: %+v", query, target)
		}
	}
	if c := Resolve("/w/demo/support/"+id, ""); c.Kind != "conversation" || c.ID != id {
		t.Fatalf("original conversation route changed: %+v", c)
	}
}
