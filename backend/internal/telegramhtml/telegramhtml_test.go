package telegramhtml

import (
	"slices"
	"strings"
	"testing"
)

// A title with line breaks stays on one line, so a cut near it never leaves
// its tag open.
func TestTruncateKeepsMultiLineTitleBalanced(t *testing.T) {
	text := strings.Repeat("x", MaxLength-20) + "\n" + Title("Buy\nsignal\nname") + "\nbody"
	got := Truncate(text, "\n…")
	if strings.Count(got, "<b>") != strings.Count(got, "</b>") {
		t.Fatalf("Truncate() left a tag open: %q", got[len(got)-20:])
	}
}

// Telegram counts the visible text: tags are left out, entities count as the
// character they stand for, and characters as UTF-16 code units.
func TestLengthCountsVisibleText(t *testing.T) {
	if got := Length(`<a href="https://t.me/bot?startapp=A&amp;B">币安 &amp; 🙂</a>`); got != 7 {
		t.Fatalf("Length() = %d, want 7", got)
	}
}

// Blocks that fit share a message; a longer one starts a new message and is
// split between lines, each part starting with its title.
func TestMessagesSplitsBetweenLines(t *testing.T) {
	line := "<b>" + strings.Repeat("x", 1000) + "</b>"
	long := Title("Buy") + strings.Repeat("\n"+line, 6)
	got := Messages(Title("Sell")+"\nA", Title("Hold")+"\nB", long)
	want := []string{
		Title("Sell") + "\nA\n\n" + Title("Hold") + "\nB",
		Title("Buy") + strings.Repeat("\n"+line, 4),
		Title("Buy") + strings.Repeat("\n"+line, 2),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Messages() = %d messages of %v characters, want %d", len(got), lengths(got), len(want))
	}
}

func lengths(texts []string) []int {
	result := make([]int, len(texts))
	for i, text := range texts {
		result[i] = Length(text)
	}
	return result
}
