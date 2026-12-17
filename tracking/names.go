package tracking

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

// Run names when the code gives none, in MLflow's style: "bold-heron-417".
var (
	adjectives = []string{"amber", "bold", "brave", "bright", "calm", "clever", "crisp", "dapper", "eager", "fierce",
		"gentle", "glowing", "honest", "keen", "lucky", "merry", "nimble", "quiet", "rare", "rogue", "silent",
		"silver", "smooth", "swift", "tidy", "vivid", "wise", "zesty", "neon", "electric", "chrome", "lunar"}
	nouns = []string{"ant", "bat", "bear", "crane", "deer", "dove", "eel", "finch", "fox", "gull", "hawk", "heron",
		"ibis", "koi", "lark", "lynx", "mole", "moth", "newt", "owl", "panda", "quail", "ram", "seal", "shrew",
		"snail", "squid", "swan", "tern", "toad", "vole", "wren", "yak"}
)

func pick(n int) int {
	v, _ := rand.Int(rand.Reader, big.NewInt(int64(n)))
	return int(v.Int64())
}

func randomName() string {
	return fmt.Sprintf("%s-%s-%d", adjectives[pick(len(adjectives))], nouns[pick(len(nouns))], pick(1000))
}
