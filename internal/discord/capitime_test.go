package discord_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/codigos-cruzados/chatisimo/internal/capitime"
	"github.com/codigos-cruzados/chatisimo/internal/fakediscord"
	"github.com/codigos-cruzados/chatisimo/internal/platform/llm"
)

const (
	capiStickerID       = "500000000000000001"
	capiAttachmentID    = "500000000000000002"
	capiLottieID        = "500000000000000003"
	capiGIFStickerID    = "500000000000000004"
	capiDocumentID      = "500000000000000005"
	capiAPNGStickerID   = "500000000000000006"
	capiVoiceID         = "500000000000000007"
	capiAudioFileID     = "500000000000000008"
	capiAudioExtraID    = "500000000000000009"
	capiVideoID         = "500000000000000010"
	capiLongVoiceID     = "500000000000000011"
	capiBigAudioID      = "500000000000000012"
	capiLongVoiceURL    = "https://cdn.discordapp.com/attachments/300000000000000001/500000000000000011/long.ogg?ex=mno"
	capiBigAudioURL     = "https://cdn.discordapp.com/attachments/300000000000000001/500000000000000012/big.mp3?ex=pqr"
	capiVoiceURL        = "https://cdn.discordapp.com/attachments/300000000000000001/500000000000000007/voice-message.ogg?ex=abc"
	capiAudioFileURL    = "https://cdn.discordapp.com/attachments/300000000000000001/500000000000000008/clip.mp3?ex=def"
	capiAudioExtraURL   = "https://cdn.discordapp.com/attachments/300000000000000001/500000000000000009/extra.wav?ex=ghi"
	capiVideoURL        = "https://cdn.discordapp.com/attachments/300000000000000001/500000000000000010/movie.mp4?ex=jkl"
	capiAttachmentURL   = "https://cdn.discordapp.com/attachments/300000000000000001/500000000000000002/photo.png?ex=abc"
	capiDocumentURL     = "https://cdn.discordapp.com/attachments/300000000000000001/500000000000000005/notes.pdf?ex=def"
	capiArrivalJSON     = `{"arrival":true,"day":"","clock":"","minutes":0}`
	capiNoArrivalJSON   = `{"arrival":false,"day":"","clock":"","minutes":0}`
	capiNowLine         = "ahora: domingo 2026-11-01 21:00"
	stickerFormatPNG    = 1
	stickerFormatAPNG   = 2
	stickerFormatLottie = 3
	stickerFormatGIF    = 4
)

// capiRead is one request the fake model received: its text and the types of its media.
type capiRead struct {
	text       string
	imageMIMEs []string
	audioMIME  string
}

// fakeCapiReader records the requests and answers each with the text scripted for the message, or
// with one configurable text.
type fakeCapiReader struct {
	mu     sync.Mutex
	answer string
	byText map[string]string
	reads  []capiRead
}

func (r *fakeCapiReader) GenerateWithMedia(_ context.Context, req llm.MediaRequest) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	read := capiRead{text: req.Text}
	for _, image := range req.Images {
		read.imageMIMEs = append(read.imageMIMEs, image.MIMEType)
	}
	if req.Audio != nil {
		read.audioMIME = req.Audio.MIMEType
	}
	r.reads = append(r.reads, read)

	for fragment, answer := range r.byText {
		if strings.Contains(req.Text, fragment) {
			return answer, nil
		}
	}

	return r.answer, nil
}

// answerFor scripts the answer to every read whose text contains fragment.
func (r *fakeCapiReader) answerFor(fragment, answer string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.byText == nil {
		r.byText = map[string]string{}
	}
	r.byText[fragment] = answer
}

func (r *fakeCapiReader) setAnswer(answer string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.answer = answer
}

func (r *fakeCapiReader) snapshot() []capiRead {
	r.mu.Lock()
	defer r.mu.Unlock()

	return slices.Clone(r.reads)
}

// fakeCapiImages serves synthetic bytes for every URL and records which were requested.
type fakeCapiImages struct {
	mu   sync.Mutex
	urls []string
}

func (f *fakeCapiImages) Fetch(_ context.Context, url string, _ int) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.urls = append(f.urls, url)

	return []byte("synthetic image bytes"), nil
}

func (f *fakeCapiImages) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.urls)
}

func publicCapiReplies(h *harness) []fakediscord.Message {
	var replies []fakediscord.Message
	for _, m := range h.fake.Visible(h.users[userA], h.guild.ChannelID) {
		if m.EphemeralFor == "" && strings.Contains(m.Content, "Capi Time") {
			replies = append(replies, m)
		}
	}

	return replies
}

func resetCapiGuildConfigsOnCleanup(t *testing.T, h *harness, guildIDs ...string) {
	t.Helper()

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), closeDeadline)
		defer cancel()

		for _, id := range guildIDs {
			scope := capitime.GuildScope{GuildID: id, CanManageGuild: true}
			_, err := h.capi.ClearGuildConfig(ctx, scope, capitime.ClearTargetAll)
			if err != nil {
				t.Errorf("cleanup ClearGuildConfig(%s): %v", id, err)
			}
		}
	})
}

func TestCapiTimeConfigAndArrivalDetectorEndToEndOverGateway(t *testing.T) {
	h := newHarness(t)
	resetCapiGuildConfigsOnCleanup(t, h, h.guild.ID)
	santiago := mustLoadSantiago(t)

	// Sunday 2026-11-01 21:00 in America/Santiago.
	h.clock.Set(time.Date(2026, time.November, 1, 21, 0, 0, 0, santiago))
	h.capiReader.setAnswer(capiNoArrivalJSON)
	h.capiReader.answerFor("mensaje: 22:30 llego", `{"arrival":true,"day":"","clock":"22:30","minutes":0}`)
	h.capiReader.answerFor("mensaje: voy altiro", capiArrivalJSON)

	mustSetUserLocale(t, h, userA, "es-419")
	mustSetUserLocale(t, h, userB, "en-US")

	// Non-manager cannot run /capitime-config set.
	denied := slashOrFail(t, h, userB, h.slashAt("/capitime-config/set", true, map[string]any{"target": userC}))
	if denied.Message == nil || denied.Message.EphemeralFor != userB || !strings.Contains(denied.Message.Content, "Manage Server") {
		t.Fatalf("non-manager /capitime-config/set = %+v, want ephemeral forbidden", denied.Message)
	}

	// DM invocation is blocked by Discord client context validation, and forged DM payloads fail with guild_only.
	if _, dmErr := h.fake.Slash(t.Context(), h.users[userA], fakediscord.Slash{Path: "/capitime-config/show"}); dmErr == nil {
		t.Fatal("unbypassed DM /capitime-config/show succeeded, want context validation error")
	}
	dmDenied := slashOrFail(t, h, userA, fakediscord.Slash{
		Path:             "/capitime-config/show",
		BypassValidation: true,
	})
	if dmDenied.Message == nil || !strings.Contains(dmDenied.Message.Content, "solo se puede usar dentro de un servidor") {
		t.Fatalf("DM /capitime-config/show = %+v, want guild-only rejection", dmDenied.Message)
	}

	// Grant ManageGuild ("32") to userA and verify invalid option rejections before setting valid config.
	mustSetGuildMemberPerms(t, h, h.guild, h.users[userA], "32")

	voiceCh := h.fake.AddTypedChannel(h.guild, "General Voice", 2)
	for _, badCall := range []struct {
		name string
		in   fakediscord.Slash
	}{
		{
			name: "empty set",
			in:   h.slashAt("/capitime-config/set", true, nil),
		},
		{
			name: "bot target",
			in:   h.slashAt("/capitime-config/set", true, map[string]any{"target": h.fake.ApplicationID()}),
		},
		{
			name: "voice channel",
			in: fakediscord.Slash{
				Guild:            &h.guild,
				Path:             "/capitime-config/set",
				Options:          map[string]any{"channel": voiceCh},
				BypassValidation: true,
			},
		},
		{
			name: "invalid locale",
			in: fakediscord.Slash{
				Guild:            &h.guild,
				Path:             "/capitime-config/set",
				Options:          map[string]any{"locale": "pt-BR"},
				BypassValidation: true,
			},
		},
		{
			name: "invalid clear target",
			in: fakediscord.Slash{
				Guild:            &h.guild,
				Path:             "/capitime-config/clear",
				Options:          map[string]any{"target": "everything"},
				BypassValidation: true,
			},
		},
	} {
		rej := slashOrFail(t, h, userA, badCall.in)
		if rej.Message == nil || rej.Message.EphemeralFor != userA {
			t.Errorf("%s: got %+v, want ephemeral rejection", badCall.name, rej.Message)
		}
	}

	setRes := slashOrFail(t, h, userA, h.slashAt("/capitime-config/set", true, map[string]any{
		"target":  userC,
		"channel": h.guild.ChannelID,
		"locale":  "es-CL",
	}))
	if setRes.Message == nil || setRes.Message.EphemeralFor != userA {
		t.Fatalf("/capitime-config/set = %+v, want ephemeral confirmation", setRes.Message)
	}
	if !strings.Contains(setRes.Message.Content, "<@"+userC+">") || !strings.Contains(setRes.Message.Content, "<#"+h.guild.ChannelID+">") {
		t.Errorf("/capitime-config/set content = %q, missing target or channel mention", setRes.Message.Content)
	}

	// /capitime-config/show displays the configured target, channel, locale, and debounce window.
	showRes := slashOrFail(t, h, userA, h.slashAt("/capitime-config/show", true, nil))
	if showRes.Message == nil || !strings.Contains(showRes.Message.Content, "<@"+userC+">") {
		t.Fatalf("/capitime-config/show = %+v, missing target user", showRes.Message)
	}

	// Create a secondary channel not in the monitored list.
	otherChannelID := h.fake.AddChannel(h.guild, "off-topic")

	// 1. Message from non-target userA in monitored channel -> silent.
	if _, sendErr := h.fake.SendUserMessage(h.users[userA], h.guild, h.guild.ChannelID, "22:30 llego"); sendErr != nil {
		t.Fatalf("SendUserMessage userA: %v", sendErr)
	}

	// 2. Message from target userC in unmonitored channel -> silent.
	if _, sendErr := h.fake.SendUserMessage(h.users[userC], h.guild, otherChannelID, "22:30 llego"); sendErr != nil {
		t.Fatalf("SendUserMessage userC otherChannel: %v", sendErr)
	}

	// 3. Past-tense message from target userC in monitored channel -> read by the model, silent.
	if _, sendErr := h.fake.SendUserMessage(h.users[userC], h.guild, h.guild.ChannelID, "ayer llegué a las 22:30"); sendErr != nil {
		t.Fatalf("SendUserMessage userC past tense: %v", sendErr)
	}
	waitFor(t, "the past-tense message to be read by the model", func() bool {
		return len(h.capiReader.snapshot()) == 1
	})

	// 4. Real arrival message from target userC in monitored channel -> triggers Capi Time reply referencing triggerMsgID!
	triggerMsgID, err := h.fake.SendUserMessage(h.users[userC], h.guild, h.guild.ChannelID, "22:30 llego")
	if err != nil {
		t.Fatalf("SendUserMessage userC arrival: %v", err)
	}

	var replyMsg fakediscord.Message
	waitFor(t, "Capi Time channel reply", func() bool {
		msgs := h.fake.Visible(h.users[userA], h.guild.ChannelID)
		for _, m := range msgs {
			if m.EphemeralFor == "" && strings.Contains(m.Content, "Capi Time") {
				replyMsg = m
				return true
			}
		}
		return false
	})

	if replyMsg.ReplyToID != triggerMsgID {
		t.Errorf("replyMsg.ReplyToID = %q, want %q", replyMsg.ReplyToID, triggerMsgID)
	}
	if !strings.Contains(replyMsg.Content, "<t:") || strings.Contains(replyMsg.Content, "\n") {
		t.Errorf("replyMsg.Content = %q, want single-line message with Discord timestamp tags", replyMsg.Content)
	}

	// 5. Immediate follow-up arrival message within 2m debounce window is suppressed.
	if _, sendErr := h.fake.SendUserMessage(h.users[userC], h.guild, h.guild.ChannelID, "voy altiro"); sendErr != nil {
		t.Fatalf("SendUserMessage userC debounced: %v", sendErr)
	}

	// Clear configuration and verify show reports unset.
	clearRes := slashOrFail(t, h, userA, h.slashAt("/capitime-config/clear", true, map[string]any{"target": "all"}))
	if clearRes.Message == nil || !strings.Contains(clearRes.Message.Content, "Sin configurar") {
		t.Errorf("/capitime-config/clear = %+v, want unset confirmation", clearRes.Message)
	}

	publicCapiCount := 0
	for _, m := range h.fake.Visible(h.users[userA], h.guild.ChannelID) {
		if m.EphemeralFor == "" && strings.Contains(m.Content, "Capi Time") {
			publicCapiCount++
		}
	}
	if publicCapiCount != 1 {
		t.Errorf("publicCapiCount = %d, want 1 (debounced second message must stay silent)", publicCapiCount)
	}

	// Only the two messages that passed every gate were read: the other member, the unmonitored
	// channel and the debounced follow-up never reached the model.
	reads := h.capiReader.snapshot()
	if len(reads) != 2 || !strings.Contains(reads[0].text, "ayer llegué") || !strings.Contains(reads[1].text, "22:30 llego") {
		t.Errorf("reads = %+v, want only the past-tense message and the arrival", reads)
	}

	assertNoUCLogLeaks(t, h, "22:30 llego", "voy altiro")
}

func TestCapiTimeReadsArrivalFromStickersAndAttachmentsOverGateway(t *testing.T) {
	h := newHarness(t)
	resetCapiGuildConfigsOnCleanup(t, h, h.guild.ID)
	santiago := mustLoadSantiago(t)

	h.clock.Set(time.Date(2026, time.November, 1, 21, 0, 0, 0, santiago))

	target := userC
	channel := h.guild.ChannelID
	_, err := h.capi.UpdateGuildConfig(
		t.Context(),
		capitime.GuildScope{GuildID: h.guild.ID, CanManageGuild: true},
		capitime.GuildConfigUpdate{TargetUserID: &target, ChannelID: &channel},
	)
	if err != nil {
		t.Fatalf("UpdateGuildConfig: %v", err)
	}

	stickerOnly := []fakediscord.StickerItem{{ID: capiStickerID, Name: "VOY", FormatType: stickerFormatPNG}}

	// A sticker from someone who is not the target is never downloaded.
	if _, sendErr := h.fake.SendUserMessageWithMedia(h.users[userA], h.guild, "", "", nil, stickerOnly); sendErr != nil {
		t.Fatalf("SendUserMessageWithMedia userA: %v", sendErr)
	}

	// Lottie stickers and non-image attachments from the target cannot be read.
	unreadable := []fakediscord.StickerItem{{ID: capiLottieID, Name: "ENTRANDING", FormatType: stickerFormatLottie}}
	document := []fakediscord.Attachment{{
		ID: capiDocumentID, Filename: "notes.pdf", ContentType: "application/pdf", URL: capiDocumentURL, Size: 10,
	}}
	if _, sendErr := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", "", document, unreadable); sendErr != nil {
		t.Fatalf("SendUserMessageWithMedia unreadable: %v", sendErr)
	}

	// A PNG sticker next to a Lottie one: only the PNG reaches the model.
	mixed := append([]fakediscord.StickerItem{}, unreadable...)
	mixed = append(mixed, stickerOnly...)
	stickerMsgID, err := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", "", nil, mixed)
	if err != nil {
		t.Fatalf("SendUserMessageWithMedia sticker: %v", err)
	}

	waitFor(t, "Capi Time reply to the sticker", func() bool {
		return len(publicCapiReplies(h)) == 1
	})
	first := publicCapiReplies(h)[0]
	if first.ReplyToID != stickerMsgID {
		t.Errorf("sticker reply ReplyToID = %q, want %q", first.ReplyToID, stickerMsgID)
	}

	urls := h.capiImages.snapshot()
	if len(urls) != 1 || !strings.HasPrefix(urls[0], "https://cdn.discordapp.com/stickers/"+capiStickerID) {
		t.Fatalf("fetched %v, want only the PNG sticker URL", urls)
	}
	reads := h.capiReader.snapshot()
	if len(reads) != 1 || reads[0].text != capiNowLine+"\nsticker: VOY" ||
		!slices.Equal(reads[0].imageMIMEs, []string{"image/png"}) || reads[0].audioMIME != "" {
		t.Fatalf("reads = %+v, want one PNG read with the sticker hint", reads)
	}

	// An image attachment is read after the debounce window passes.
	h.clock.Advance(3 * time.Minute)
	photo := []fakediscord.Attachment{{
		ID: capiAttachmentID, Filename: "photo.png", ContentType: "image/png", URL: capiAttachmentURL, Size: 2048,
	}}
	attachmentMsgID, err := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", "", photo, nil)
	if err != nil {
		t.Fatalf("SendUserMessageWithMedia attachment: %v", err)
	}

	waitFor(t, "Capi Time reply to the attachment", func() bool {
		return len(publicCapiReplies(h)) == 2
	})
	if second := publicCapiReplies(h)[1]; second.ReplyToID != attachmentMsgID {
		t.Errorf("attachment reply ReplyToID = %q, want %q", second.ReplyToID, attachmentMsgID)
	}
	if urls = h.capiImages.snapshot(); len(urls) != 2 || urls[1] != capiAttachmentURL {
		t.Fatalf("fetched %v, want the attachment URL second", urls)
	}

	// A GIF sticker keeps its type.
	h.clock.Advance(3 * time.Minute)
	gif := []fakediscord.StickerItem{{ID: capiGIFStickerID, Name: "Ya voy", FormatType: stickerFormatGIF}}
	if _, sendErr := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", "", nil, gif); sendErr != nil {
		t.Fatalf("SendUserMessageWithMedia gif: %v", sendErr)
	}

	waitFor(t, "Capi Time reply to the GIF sticker", func() bool {
		return len(publicCapiReplies(h)) == 3
	})
	reads = h.capiReader.snapshot()
	if len(reads) != 3 || !slices.Equal(reads[2].imageMIMEs, []string{"image/gif"}) {
		t.Errorf("reads = %+v, want the GIF sticker read as image/gif", reads)
	}

	// An APNG sticker is read as a PNG image.
	h.clock.Advance(3 * time.Minute)
	apng := []fakediscord.StickerItem{{ID: capiAPNGStickerID, Name: "Voy ya", FormatType: stickerFormatAPNG}}
	if _, sendErr := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", "", nil, apng); sendErr != nil {
		t.Fatalf("SendUserMessageWithMedia apng: %v", sendErr)
	}

	waitFor(t, "Capi Time reply to the APNG sticker", func() bool {
		return len(publicCapiReplies(h)) == 4
	})
	reads = h.capiReader.snapshot()
	if len(reads) != 4 || !slices.Equal(reads[3].imageMIMEs, []string{"image/png"}) {
		t.Errorf("reads = %+v, want the APNG sticker read as image/png", reads)
	}

	assertNoUCLogLeaks(t, h, "VOY", "Ya voy", "Voy ya", "ENTRANDING", capiAttachmentURL, capiDocumentURL, "photo.png")
}

func TestCapiTimeReadsArrivalFromVoiceMessagesAndAudioFilesOverGateway(t *testing.T) {
	h := newHarness(t)
	resetCapiGuildConfigsOnCleanup(t, h, h.guild.ID)
	santiago := mustLoadSantiago(t)

	h.clock.Set(time.Date(2026, time.November, 1, 21, 0, 0, 0, santiago))

	target := userC
	channel := h.guild.ChannelID
	_, err := h.capi.UpdateGuildConfig(
		t.Context(),
		capitime.GuildScope{GuildID: h.guild.ID, CanManageGuild: true},
		capitime.GuildConfigUpdate{TargetUserID: &target, ChannelID: &channel},
	)
	if err != nil {
		t.Fatalf("UpdateGuildConfig: %v", err)
	}

	voice := []fakediscord.Attachment{{
		ID: capiVoiceID, Filename: "voice-message.ogg", ContentType: "audio/ogg", URL: capiVoiceURL,
		Size: 4096, DurationSecs: 4.5, IsVoiceMessage: true,
	}}

	// A voice message from someone who is not the target is never downloaded.
	if _, sendErr := h.fake.SendUserMessageWithMedia(h.users[userA], h.guild, "", "", voice, nil); sendErr != nil {
		t.Fatalf("SendUserMessageWithMedia userA: %v", sendErr)
	}

	// A video from the target cannot be read.
	video := []fakediscord.Attachment{{
		ID: capiVideoID, Filename: "movie.mp4", ContentType: "video/mp4", URL: capiVideoURL, Size: 4096,
	}}
	if _, sendErr := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", "", video, nil); sendErr != nil {
		t.Fatalf("SendUserMessageWithMedia video: %v", sendErr)
	}

	// A voice message longer than the supported limit, and one larger than the size limit, are ignored.
	tooLong := []fakediscord.Attachment{{
		ID: capiLongVoiceID, Filename: "long.ogg", ContentType: "audio/ogg", URL: capiLongVoiceURL,
		Size: 4096, DurationSecs: llm.MaxAudioSeconds + 1, IsVoiceMessage: true,
	}}
	if _, sendErr := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", "", tooLong, nil); sendErr != nil {
		t.Fatalf("SendUserMessageWithMedia long voice: %v", sendErr)
	}
	tooBig := []fakediscord.Attachment{{
		ID: capiBigAudioID, Filename: "big.mp3", ContentType: "audio/mpeg", URL: capiBigAudioURL,
		Size: llm.MaxAudioBytes + 1,
	}}
	if _, sendErr := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", "", tooBig, nil); sendErr != nil {
		t.Fatalf("SendUserMessageWithMedia big audio: %v", sendErr)
	}

	// A voice message from the target gets a reply.
	voiceMsgID, err := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", "", voice, nil)
	if err != nil {
		t.Fatalf("SendUserMessageWithMedia voice: %v", err)
	}

	waitFor(t, "Capi Time reply to the voice message", func() bool {
		return len(publicCapiReplies(h)) == 1
	})
	if first := publicCapiReplies(h)[0]; first.ReplyToID != voiceMsgID {
		t.Errorf("voice message reply ReplyToID = %q, want %q", first.ReplyToID, voiceMsgID)
	}
	if urls := h.capiImages.snapshot(); !slices.Equal(urls, []string{capiVoiceURL}) {
		t.Fatalf("fetched %v, want only the target's voice message", urls)
	}
	reads := h.capiReader.snapshot()
	if len(reads) != 1 || reads[0].text != capiNowLine || reads[0].audioMIME != "audio/ogg" || len(reads[0].imageMIMEs) != 0 {
		t.Fatalf("reads = %+v, want one audio/ogg read without message text", reads)
	}

	// An audio file without duration is read after the debounce window passes.
	h.clock.Advance(3 * time.Minute)
	file := []fakediscord.Attachment{{
		ID: capiAudioFileID, Filename: "clip.mp3", ContentType: "audio/mpeg", URL: capiAudioFileURL, Size: 8192,
	}}
	fileMsgID, err := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", "", file, nil)
	if err != nil {
		t.Fatalf("SendUserMessageWithMedia audio file: %v", err)
	}

	waitFor(t, "Capi Time reply to the audio file", func() bool {
		return len(publicCapiReplies(h)) == 2
	})
	if second := publicCapiReplies(h)[1]; second.ReplyToID != fileMsgID {
		t.Errorf("audio file reply ReplyToID = %q, want %q", second.ReplyToID, fileMsgID)
	}
	reads = h.capiReader.snapshot()
	if len(reads) != 2 || reads[1].audioMIME != "audio/mpeg" {
		t.Errorf("reads = %+v, want the file read as audio/mpeg", reads)
	}

	// Several audios in one message cost one read: the first one.
	h.clock.Advance(3 * time.Minute)
	many := []fakediscord.Attachment{
		file[0],
		{ID: capiAudioExtraID, Filename: "extra.wav", ContentType: "audio/wav", URL: capiAudioExtraURL, Size: 100},
		voice[0],
	}
	if _, sendErr := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", "", many, nil); sendErr != nil {
		t.Fatalf("SendUserMessageWithMedia many audios: %v", sendErr)
	}

	waitFor(t, "Capi Time reply to the message with several audios", func() bool {
		return len(publicCapiReplies(h)) == 3
	})
	if urls := h.capiImages.snapshot(); !slices.Equal(urls, []string{capiVoiceURL, capiAudioFileURL, capiAudioFileURL}) {
		t.Errorf("fetched %v, want one fetch per message and none for the video or the extra audios", urls)
	}

	assertNoUCLogLeaks(t, h, "voice-message.ogg", "clip.mp3", "extra.wav", "movie.mp4", "long.ogg", "big.mp3",
		capiVoiceURL, capiAudioFileURL, capiAudioExtraURL, capiVideoURL)
}

func TestCapiTimeReadsCaptionImageAndVoiceAsOneMessageOverGateway(t *testing.T) {
	h := newHarness(t)
	resetCapiGuildConfigsOnCleanup(t, h, h.guild.ID)
	santiago := mustLoadSantiago(t)

	h.clock.Set(time.Date(2026, time.November, 1, 21, 0, 0, 0, santiago))

	target := userC
	channel := h.guild.ChannelID
	_, err := h.capi.UpdateGuildConfig(
		t.Context(),
		capitime.GuildScope{GuildID: h.guild.ID, CanManageGuild: true},
		capitime.GuildConfigUpdate{TargetUserID: &target, ChannelID: &channel},
	)
	if err != nil {
		t.Fatalf("UpdateGuildConfig: %v", err)
	}

	const caption = "miren lo que les traje"
	media := []fakediscord.Attachment{
		{ID: capiAttachmentID, Filename: "photo.png", ContentType: "image/png", URL: capiAttachmentURL, Size: 2048},
		{
			ID: capiVoiceID, Filename: "voice-message.ogg", ContentType: "audio/ogg", URL: capiVoiceURL,
			Size: 4096, DurationSecs: 4.5,
		},
	}
	stickers := []fakediscord.StickerItem{{ID: capiStickerID, Name: "VOY", FormatType: stickerFormatPNG}}

	msgID, err := h.fake.SendUserMessageWithMedia(h.users[userC], h.guild, "", caption, media, stickers)
	if err != nil {
		t.Fatalf("SendUserMessageWithMedia: %v", err)
	}

	waitFor(t, "Capi Time reply to the caption with media", func() bool {
		return len(publicCapiReplies(h)) == 1
	})
	if reply := publicCapiReplies(h)[0]; reply.ReplyToID != msgID {
		t.Errorf("reply ReplyToID = %q, want %q", reply.ReplyToID, msgID)
	}

	reads := h.capiReader.snapshot()
	if len(reads) != 1 {
		t.Fatalf("reads = %+v, want the whole message judged in exactly one read", reads)
	}
	if reads[0].text != capiNowLine+"\nmensaje: "+caption+"\nsticker: VOY" {
		t.Errorf("read text = %q, want the caption and the sticker hint", reads[0].text)
	}
	if !slices.Equal(reads[0].imageMIMEs, []string{"image/png", "image/png"}) || reads[0].audioMIME != "audio/ogg" {
		t.Errorf("read = %+v, want the attachment, the sticker and the voice message", reads[0])
	}
	if urls := h.capiImages.snapshot(); len(urls) != 3 {
		t.Errorf("fetched %v, want the attachment, the sticker and the voice message once each", urls)
	}

	assertNoUCLogLeaks(t, h, caption, "VOY", "photo.png", "voice-message.ogg", capiAttachmentURL, capiVoiceURL)
}

func TestCapiTimeStaysSilentWhenTheModelSeesNoArrivalOverGateway(t *testing.T) {
	h := newHarness(t)
	resetCapiGuildConfigsOnCleanup(t, h, h.guild.ID)
	santiago := mustLoadSantiago(t)

	// Monday 2026-11-02 17:24 in America/Santiago.
	h.clock.Set(time.Date(2026, time.November, 2, 17, 24, 0, 0, santiago))
	h.capiReader.setAnswer(capiNoArrivalJSON)
	h.capiReader.answerFor("mensaje: 22:30 llego", `{"arrival":true,"day":"","clock":"22:30","minutes":0}`)

	target := userC
	channel := h.guild.ChannelID
	_, err := h.capi.UpdateGuildConfig(
		t.Context(),
		capitime.GuildScope{GuildID: h.guild.ID, CanManageGuild: true},
		capitime.GuildConfigUpdate{TargetUserID: &target, ChannelID: &channel},
	)
	if err != nil {
		t.Fatalf("UpdateGuildConfig: %v", err)
	}

	const comment = "Dia lunes 17:24 y se cayo el servidor"
	if _, sendErr := h.fake.SendUserMessage(h.users[userC], h.guild, h.guild.ChannelID, comment); sendErr != nil {
		t.Fatalf("SendUserMessage comment: %v", sendErr)
	}

	waitFor(t, "the comment to be read by the model", func() bool {
		return len(h.capiReader.snapshot()) == 1
	})
	if read := h.capiReader.snapshot()[0]; read.text != "ahora: lunes 2026-11-02 17:24\nmensaje: "+comment {
		t.Errorf("read text = %q, want the comment next to the current instant", read.text)
	}

	// A promise is handled after the comment, so its reply proves the comment got none.
	arrivalID, err := h.fake.SendUserMessage(h.users[userC], h.guild, h.guild.ChannelID, "22:30 llego")
	if err != nil {
		t.Fatalf("SendUserMessage arrival: %v", err)
	}

	waitFor(t, "Capi Time reply to the later arrival", func() bool {
		return len(publicCapiReplies(h)) == 1
	})
	if reply := publicCapiReplies(h)[0]; reply.ReplyToID != arrivalID {
		t.Errorf("reply ReplyToID = %q, want the arrival message %q and none for the comment", reply.ReplyToID, arrivalID)
	}

	assertNoUCLogLeaks(t, h, comment, "se cayo el servidor", "22:30 llego")
}

func TestCapiTimeReadsAPromiseSplitAcrossMessagesOverGateway(t *testing.T) {
	h := newHarness(t)
	resetCapiGuildConfigsOnCleanup(t, h, h.guild.ID)
	santiago := mustLoadSantiago(t)

	h.clock.Set(time.Date(2026, time.November, 1, 21, 0, 0, 0, santiago))
	h.capiReader.setAnswer(capiNoArrivalJSON)
	h.capiReader.answerFor("mensaje: me conecto", `{"arrival":true,"day":"","clock":"22:00","minutes":0}`)

	target := userC
	channel := h.guild.ChannelID
	_, err := h.capi.UpdateGuildConfig(
		t.Context(),
		capitime.GuildScope{GuildID: h.guild.ID, CanManageGuild: true},
		capitime.GuildConfigUpdate{TargetUserID: &target, ChannelID: &channel},
	)
	if err != nil {
		t.Fatalf("UpdateGuildConfig: %v", err)
	}

	const (
		firstPart  = "a las 10"
		secondPart = "me conecto"
	)
	if _, sendErr := h.fake.SendUserMessage(h.users[userC], h.guild, h.guild.ChannelID, firstPart); sendErr != nil {
		t.Fatalf("SendUserMessage first part: %v", sendErr)
	}

	waitFor(t, "the first part to be read by the model", func() bool {
		return len(h.capiReader.snapshot()) == 1
	})
	if read := h.capiReader.snapshot()[0]; read.text != capiNowLine+"\nmensaje: "+firstPart {
		t.Errorf("first read text = %q, want the first part alone", read.text)
	}

	secondID, err := h.fake.SendUserMessage(h.users[userC], h.guild, h.guild.ChannelID, secondPart)
	if err != nil {
		t.Fatalf("SendUserMessage second part: %v", err)
	}

	waitFor(t, "Capi Time reply to the message that completes the promise", func() bool {
		return len(publicCapiReplies(h)) == 1
	})
	if reply := publicCapiReplies(h)[0]; reply.ReplyToID != secondID {
		t.Errorf("reply ReplyToID = %q, want the second part %q and none for the first", reply.ReplyToID, secondID)
	}

	reads := h.capiReader.snapshot()
	if len(reads) != 2 {
		t.Fatalf("reads = %+v, want one read per message", reads)
	}
	if want := capiNowLine + "\nanterior: " + firstPart + "\nmensaje: " + secondPart; reads[1].text != want {
		t.Errorf("second read text = %q, want %q", reads[1].text, want)
	}

	assertNoUCLogLeaks(t, h, firstPart, secondPart)
}
