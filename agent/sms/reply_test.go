package sms

import (
	svcsms "mu/service/sms"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReplyLimits(t *testing.T) {
	for _, channel := range []svcsms.Channel{svcsms.ChannelWhatsApp, svcsms.ChannelSMS} {
		limit := replyLimitFor(channel)
		got := fitReply(strings.Repeat("€", 2000), limit)
		if !utf8.ValidString(got) || len(got) > limit || !strings.HasSuffix(got, "…") {
			t.Fatal(channel, len(got))
		}
	}
}
