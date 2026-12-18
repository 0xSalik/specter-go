package fun

import (
	"math/rand"
	"strings"

	"github.com/0xSalik/specter/internal/core"
)

// yoMamaPool is the offline fallback for /urmom when the remote jokes API
// is unreachable (it currently times out behind a dead origin).
var yoMamaPool = []string{
	"Yo mama is so old, her birth certificate says expired.",
	"Yo mama is so tall, she tripped over a satellite.",
	"Yo mama is so fat, when she wears a red dress everyone yells 'Kool-Aid!'",
	"Yo mama is so slow, it takes her two hours to watch 60 Minutes.",
	"Yo mama is so hairy, Bigfoot took a picture of her.",
	"Yo mama is so classy, she uses mouthwash to gargle her wine.",
	"Yo mama is so ugly, she made an onion cry.",
	"Yo mama is so dumb, she got locked in a grocery store and starved.",
	"Yo mama is so loud, she annoyed the neighbors... in the next town.",
	"Yo mama's so fat, she fell off the couch and got stuck between the TV and the remote.",
	"Yo mama is so old, she knew Burger King's dad.",
	"Yo mama is so poor, her family eats cereal with a fork to save milk.",
	"Yo mama is so fat, her high school graduation picture was an aerial view.",
	"Yo mama is so stupid, she thought a quarterback was a refund.",
	"Yo mama is so short, she poses for pictures sitting on a dime.",
	"Yo mama is so lazy, she has a remote control for the remote control.",
	"Yo mama is so tall, when she orders a shower she gets wet from the waist down first.",
	"Yo mama is so ugly, her shadow refuses to follow her.",
	"Yo mama's so fat, when she steps on the scale it reads 'to be continued'.",
	"Yo mama is so old, her diary is written in hieroglyphics.",
	"Yo mama is so poor, ducks throw bread at her.",
	"Yo mama is so fat, she left footprints in concrete.",
	"Yo mama is so dumb, when she heard the science channel was coming to town she put on her lab coat.",
	"Yo mama is so hairy, she was mistaken for a Sasquatch contestant.",
}

func randomYoMama() string {
	return yoMamaPool[rand.Intn(len(yoMamaPool))]
}

func handleFlip(c *core.Context) {
	result := "Heads"
	if rand.Intn(2) == 1 {
		result = "Tails"
	}
	_ = c.Reply(c.Embed().Title("Coin Flip").Description("The coin landed on **" + result + "**.").Build())
}

var threatPool = []string{
	"I will alphabetize your bookshelf incorrectly.",
	"I will replace your coffee with decaf.",
	"I will set all your clocks five minutes fast.",
	"I will leave one sock unmatched, forever.",
	"I will reply-all to that email.",
	"I will move your mouse pointer one pixel at a time.",
	"I will breathe near your sourdough starter.",
	"I will rename all your files to 'final_final_v2'.",
	"I will adjust your thermostat by a single degree.",
	"I will untuck your fitted sheet.",
	"I will close all your browser tabs.",
	"I will turn your autocorrect to a different dialect.",
	"I will eat the last slice and leave the empty box.",
	"I will park slightly over the line next to you.",
	"I will whistle a song you can't identify.",
	"I will swap your salt and sugar.",
	"I will let the screen door slam.",
	"I will read the ending of your book aloud.",
	"I will set your ringtone to a marimba.",
	"I will leave the gas tank on empty.",
	"I will fold your laundry with the seams out.",
	"I will use your good scissors on tape.",
	"I will leave voicemails instead of texting.",
	"I will reorganize your spice rack by vibe.",
	"I will leave 2% battery on every device.",
	"I will hum the wrong tune at the right moment.",
	"I will tell you the score before you watch it.",
	"I will leave the printer out of paper.",
	"I will respond only with 'k'.",
	"I will put the milk back with two drops left.",
}

func handleThreats(c *core.Context) {
	idx := rand.Perm(len(threatPool))[:3]
	var sb strings.Builder
	for _, i := range idx {
		sb.WriteString("• " + threatPool[i] + "\n")
	}
	_ = c.Reply(c.Embed().Title("A Stern Warning").Description(sb.String()).Build())
}

func handleUwuify(c *core.Context) {
	text := c.StringOpt("text", "")
	_ = c.Reply(c.Embed().Title("uwuified").Description(Uwuify(text)).Build())
}

// Uwuify performs the text transformation. Exported for unit testing.
func Uwuify(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	prevSpace := true
	for _, r := range s {
		switch r {
		case 'r', 'l':
			b.WriteRune('w')
		case 'R', 'L':
			b.WriteRune('W')
		default:
			b.WriteRune(r)
		}
		_ = prevSpace
	}
	out := b.String()
	out = strings.ReplaceAll(out, "th", "d")
	if rand.Intn(2) == 0 {
		out += " nya~"
	}
	return out
}
