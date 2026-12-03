package server

import (
	"fmt"
	"strings"
	"testing"
	"unicode"
)

// TestSkillZipErrorsLocalized guards the F3b skill_zip.go bundle: every user-facing
// skill-upload error response (fsUploadSkill surfaces these via
// writeErr(400, err.Error()), see server_mgmt.go) must be English, and no zip-method
// display name may carry Korean Hangul or Chinese Han. Reverting any of these
// literals to Korean or Chinese fails here.
func TestSkillZipErrorsLocalized(t *testing.T) {
	// Message constants rendered with sample arguments.
	assertEnglishError(t, "errSkillZipParse",
		fmt.Errorf(errSkillZipParse, fmt.Errorf("boom")).Error())
	assertEnglishError(t, "errSkillZipEncrypted",
		fmt.Sprintf(errSkillZipEncrypted, "demo/SKILL.md"))
	assertEnglishError(t, "errSkillZipUnsupported",
		fmt.Sprintf(errSkillZipUnsupported, "LZMA", 14, "demo/SKILL.md"))

	// A non-zip upload must reach the user as an English hint, not a raw stdlib error.
	if _, err := newSkillZipReader([]byte("this is not a zip archive")); err == nil {
		t.Fatal("non-zip input must return an error")
	} else {
		assertEnglishError(t, "newSkillZipReader", err.Error())
		if !strings.Contains(err.Error(), "archive file") {
			t.Fatalf("parse error = %q, want an 'archive file' hint", err.Error())
		}
	}

	// No zip-method display name may carry a Korean Hangul syllable or a Chinese
	// Han ideograph.
	for m, name := range zipMethodNames {
		for _, r := range name {
			if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hangul, r) {
				t.Fatalf("zipMethodNames[%d] = %q still carries CJK text", m, name)
			}
		}
	}
	assertEnglishError(t, "zipMethodName(AES)", zipMethodName(zipMethodAES))
	assertEnglishError(t, "zipMethodName(unknown)", zipMethodName(0xffff))
}
