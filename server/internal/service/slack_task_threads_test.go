package service

import "testing"

func TestSlackTaskShareRecognizesOnlySingleHelpinTask(t *testing.T) {
	s := &SlackService{appURL: "https://app.example/helpin"}
	base := s.appURL + "/w/team/pm/"
	const id = "6ec87beb-8360-4101-a805-19077bbcf142"
	direct := base + "tasks/" + id
	if target := s.sharedTask("See <" + direct + "|checkout>"); target.ID != id || target.Slug != "team" {
		t.Fatalf("direct link lost its task: %+v", target)
	}
	if target := s.sharedTask("<" + base + "board?view=all&amp;task=TEAM-3>"); target.Task != "TEAM-3" {
		t.Fatalf("overlay lost its task: %+v", target)
	}
	for _, input := range []string{
		"https://app.example.attacker.invalid/helpin/w/team/pm/tasks/" + id,
		"https://app.example@another.example/helpin/w/team/pm/tasks/" + id,
		direct + " " + base + "board?task=TEAM-7",
		base + "board",
		"TEAM-3",
	} {
		if s.sharedTask(input).Kind != "" {
			t.Errorf("unexpected prompt for %q", input)
		}
	}
}

func TestSlackTaskThreadPermalink(t *testing.T) {
	const domain = "https://sample.slack.com"
	const path = "/archives/C123/p1730000001000002"
	ch, ts, host, err := parseSlackThread(domain + path + "?thread_ts=1730000000.000001&cid=C123")
	if err != nil || ch != "C123" || ts != "1730000000.000001" || host != "sample.slack.com" {
		t.Fatalf("wrong thread root: %s %s %s %v", ch, ts, host, err)
	}
	for _, input := range []string{"http://sample.slack.com" + path, domain + ".invalid" + path, domain + "/archives/D123/p1730000001000002", domain + path + "?thread_ts=no", domain + "/archives/C123/p10"} {
		if _, _, _, err := parseSlackThread(input); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}
