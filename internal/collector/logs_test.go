package collector

import "testing"

func TestContainerIncluded(t *testing.T) {
	filter := NewLogFilter(nil, []string{"uptriva-*"}, nil)
	if !filter.containerIncluded("gitea") {
		t.Error("normal container must be included with no include list")
	}
	if filter.containerIncluded("uptriva-docker-connector") {
		t.Error("self-exclusion by pattern failed")
	}
}

func TestIncludeListRestricts(t *testing.T) {
	filter := NewLogFilter([]string{"web", "api-*"}, nil, nil)
	if !filter.containerIncluded("web") || !filter.containerIncluded("api-server") {
		t.Error("include patterns must match")
	}
	if filter.containerIncluded("database") {
		t.Error("container outside include list must be excluded")
	}
}

func TestExcludeBeatsInclude(t *testing.T) {
	filter := NewLogFilter([]string{"web*"}, []string{"web-debug"}, nil)
	if filter.containerIncluded("web-debug") {
		t.Error("exclusion must win over inclusion")
	}
	if !filter.containerIncluded("web-prod") {
		t.Error("non-excluded include match must pass")
	}
}

func TestMessageExcluded(t *testing.T) {
	filter := NewLogFilter(nil, nil, []string{"healthz", "^debug:"})
	if !filter.messageExcluded("GET /healthz") {
		t.Error("regex message exclusion failed")
	}
	if filter.messageExcluded("error: real problem") {
		t.Error("real error wrongly excluded")
	}
}

func TestInvalidRegexIgnored(t *testing.T) {
	filter := NewLogFilter(nil, nil, []string{"[broken"})
	if len(filter.messages) != 0 {
		t.Error("invalid regex must be skipped")
	}
}
