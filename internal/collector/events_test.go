package collector

import "testing"

func TestEventSeverity(t *testing.T) {
	cases := map[string]string{
		"oom":                      "critical",
		"die":                      "warning",
		"kill":                     "warning",
		"health_status: unhealthy": "warning",
		"health_status: healthy":   "info",
		"start":                    "info",
		"create":                   "info",
		"destroy":                  "info",
		"something-unexpected":     "info",
	}
	for action, want := range cases {
		if got := eventSeverity(action); got != want {
			t.Errorf("eventSeverity(%q) = %q, want %q", action, got, want)
		}
	}
}

func TestTrackedAction(t *testing.T) {
	tracked := []string{"start", "stop", "die", "kill", "oom", "restart", "pause", "unpause", "create", "destroy", "health_status: unhealthy"}
	for _, a := range tracked {
		if !trackedAction(a) {
			t.Errorf("trackedAction(%q) = false, want true", a)
		}
	}
	untracked := []string{"exec_create", "exec_start", "attach", "connect", "rename", ""}
	for _, a := range untracked {
		if trackedAction(a) {
			t.Errorf("trackedAction(%q) = true, want false", a)
		}
	}
}
