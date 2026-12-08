package log

import (
	"os"
	"testing"
)

func TestAppLogIdentityDistinguishesSameSizeFiles(t *testing.T) {
	identity := func() string {
		t.Helper()
		file, err := os.CreateTemp(t.TempDir(), "log-")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			t.Fatal(err)
		}
		return fileIdentity(file, info)
	}
	if first, second := identity(), identity(); first == "" || second == "" || first == second {
		t.Fatalf("file identities: %q, %q", first, second)
	}
}
