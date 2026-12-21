package deutschewohnen

import (
	"testing"

	"apartbot/internal/adapters/vonoviaapi"
)

func TestSourceUsesItsSite(t *testing.T) {
	if vonoviaapi.DeutscheWohnen.Source != Name {
		t.Fatal("site source key differs from the source name", vonoviaapi.DeutscheWohnen.Source)
	}

	if NewClient(nil) == nil || NewParser().Version() != "1" {
		t.Fatal("source not created")
	}
}
