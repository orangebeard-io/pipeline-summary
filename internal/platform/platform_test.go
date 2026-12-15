package platform

import "testing"

func TestOnlyOurOwnCommentForTheSameKeyIsRecognised(t *testing.T) {
	cases := []struct {
		key, body string
		ours      bool
	}{
		{"", Body("", "x"), true},
		{"", "plain comment", false},
		{"", Body("other", "x"), false},
		{"other", Body("other", "x"), true},
		{"other", Body("", "x"), false},
		{"", "quoted: " + Marker("") + "\nmore", false},
	}
	for _, c := range cases {
		if got := IsOurs(c.key, c.body); got != c.ours {
			t.Errorf("IsOurs(%q, %q) = %v", c.key, c.body, got)
		}
	}
}
