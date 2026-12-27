package webui

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/BubbleBubbleIce/skillsend/core"
)

// A preview authorizes exactly one repository, ref, Skill and commit. Keep
// the proof with the UI rather than retaining a list of previews in memory.
var reviewKey = rand.Text()

func reviewMAC(entry core.ImportSkillRequest, head string) []byte {
	entry.TargetSha = head
	mac := hmac.New(sha256.New, []byte(reviewKey))
	_ = json.NewEncoder(mac).Encode(entry)
	return mac.Sum(nil)
}

func reviewedFiles(entry core.ImportSkillRequest, preview core.RemoteSkillPreview) any {
	return struct {
		core.RemoteSkillPreview
		FileToken string `json:"fileToken"`
	}{preview, hex.EncodeToString(reviewMAC(entry, preview.Head))}
}

func verifyReviewed(entry core.ImportSkillRequest, head, token string) bool {
	sig, err := hex.DecodeString(token)
	return err == nil && head != "" && hmac.Equal(sig, reviewMAC(entry, head))
}
