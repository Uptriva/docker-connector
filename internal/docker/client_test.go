package docker

import "testing"

func TestParseHost(t *testing.T) {
	cases := []struct {
		in      string
		scheme  string
		address string
		wantErr bool
	}{
		{"unix:///var/run/docker.sock", "unix", "/var/run/docker.sock", false},
		{"/var/run/docker.sock", "unix", "/var/run/docker.sock", false},
		{"tcp://192.168.1.10:2375", "tcp", "192.168.1.10:2375", false},
		{"https://docker.example.com:2376", "tcp", "docker.example.com:2376", false},
		{"http://docker.example.com:2375", "tcp", "docker.example.com:2375", false},
		{"", "", "", true},
		{"ftp://nope", "", "", true},
	}
	for _, c := range cases {
		scheme, address, err := parseHost(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("parseHost(%q) expected error, got %q/%q", c.in, scheme, address)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseHost(%q) unexpected error: %v", c.in, err)
			continue
		}
		if scheme != c.scheme || address != c.address {
			t.Errorf("parseHost(%q) = %q/%q, want %q/%q", c.in, scheme, address, c.scheme, c.address)
		}
	}
}
