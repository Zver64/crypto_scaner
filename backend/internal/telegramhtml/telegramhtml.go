// Package telegramhtml writes the parts of Telegram HTML messages that
// several senders share.
package telegramhtml

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf16"

	"crypto-scanner/internal/market"
)

// MaxLength is Telegram's limit on the text of a message, as Length counts
// it.
const MaxLength = 4096

// Coins links the coins of messages to the Main Mini App of a bot. The zero
// value knows no bot.
type Coins struct {
	botUsername func() string
}

// NewCoins links coins to the Main Mini App of the bot botUsername names,
// which opens the coin passed as its start parameter. botUsername returns an
// empty name while the bot is not known, and must be safe for concurrent use.
func NewCoins(botUsername func() string) Coins {
	return Coins{botUsername: botUsername}
}

// Symbol links symbol to its page in the Mini App, while the bot is known,
// followed by a link to its Binance Spot pair, on one line; a symbol without
// a Spot pair is only escaped.
func (coins Coins) Symbol(symbol string) string {
	text := OneLine(symbol)
	binance, ok := market.BinanceSpotURL(symbol)
	if !ok {
		return text
	}
	if coins.botUsername != nil {
		if bot := coins.botUsername(); bot != "" {
			text = link("https://t.me/"+url.PathEscape(bot)+"?startapp="+url.QueryEscape(market.NormalizeSymbol(symbol)), text)
		}
	}
	return text + " · " + link(binance, "Binance")
}

func link(href, text string) string {
	return `<a href="` + html.EscapeString(href) + `">` + text + "</a>"
}

// Title writes text as a bold message title, escaped and on one line.
func Title(text string) string {
	return "<b>" + OneLine(text) + "</b>"
}

// lineBreaks are replaced by spaces in text that must stay on one line.
var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

// OneLine escapes text and joins its lines, so Truncate and Messages never
// cut it.
func OneLine(text string) string {
	return html.EscapeString(lineBreaks.Replace(text))
}

// tags matches the tags of Telegram HTML; attribute values are escaped, so
// they hold no ">".
var tags = regexp.MustCompile(`<[^>]*>`)

// Length is the length of text, Telegram HTML, as Telegram counts it: the
// UTF-16 code units of the text without its tags and with its entities
// decoded.
func Length(text string) int {
	length := 0
	for _, character := range html.UnescapeString(tags.ReplaceAllString(text, "")) {
		length += utf16.RuneLen(character)
	}
	return length
}

// Truncate ends text, whose tags each open and close within one line, at the
// last line that fits MaxLength with marker, so no tag is cut.
func Truncate(text, marker string) string {
	if Length(text) <= MaxLength {
		return text
	}
	lines := strings.Split(text, "\n")
	kept, length := 0, Length(marker)
	for i, line := range lines[:len(lines)-1] {
		length += Length(line)
		if i > 0 {
			length += len("\n")
		}
		if length > MaxLength {
			break
		}
		kept++
	}
	return strings.Join(lines[:kept], "\n") + marker
}

// Messages joins blocks, separated by blank lines, into as few messages as
// fit MaxLength, in order. A block starts a new message unless it fits whole
// after the previous one, and a block too long for one message is split
// between its lines, each part after the first starting with the block's
// first line, its title. The tags of blocks each open and close within one
// line, and every line fits a message after its title.
func Messages(blocks ...string) []string {
	var messages []string
	text, length := "", 0
	fits := func(separator string, partLength int) bool {
		if text == "" {
			return partLength <= MaxLength
		}
		return length+len(separator)+partLength <= MaxLength
	}
	add := func(separator, part string, partLength int) {
		if text != "" {
			text += separator
			length += len(separator)
		}
		text += part
		length += partLength
	}
	flush := func() {
		messages = append(messages, text)
		text, length = "", 0
	}
	for _, block := range blocks {
		blockLength := Length(block)
		if text != "" && !fits("\n\n", blockLength) {
			flush()
		}
		if fits("\n\n", blockLength) {
			add("\n\n", block, blockLength)
			continue
		}
		lines := strings.Split(block, "\n")
		title := lines[0]
		for i, line := range lines {
			lineLength := Length(line)
			if i > 0 && !fits("\n", lineLength) {
				flush()
				add("", title, Length(title))
			}
			add("\n", line, lineLength)
		}
	}
	if text != "" {
		flush()
	}
	return messages
}
