// Package capitime detects arrival promises from a configured target member in Discord guild
// channels, translates the claimed arrival into an exaggerated "Capi Time" prediction (with an
// occasional on-time miracle easter egg), and generates single-line Chilean Spanish banter.
package capitime

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/codigos-cruzados/chatisimo/internal/platform/llm"
)

// Timezone is the IANA timezone name used for all Capi Time arrival calculations.
const Timezone = "America/Santiago"

// MaxMonitoredChannels is the maximum number of restricted channels a single guild can configure.
const MaxMonitoredChannels = 50

// Locale identifies the language used for Capi Time banter and configuration views in a guild.
type Locale string

// Supported guild locales for Capi Time.
const (
	LocaleESCL Locale = "es-CL"
	LocaleENUS Locale = "en-US"
)

// ClearTarget selects which subset of a guild's Capi Time configuration to reset.
type ClearTarget string

// Supported targets for ClearGuildConfig.
const (
	ClearTargetAll      ClearTarget = "all"
	ClearTargetUser     ClearTarget = "target"
	ClearTargetChannels ClearTarget = "channels"
	ClearTargetLocale   ClearTarget = "locale"
)

// GuildScope carries the guild snowflake and caller authorization bit for guild configuration
// commands.
type GuildScope struct {
	GuildID        string
	CanManageGuild bool
}

// GuildConfig holds the persisted Capi Time settings for a single Discord guild.
type GuildConfig struct {
	GuildID           string
	TargetUserID      string
	EnabledChannelIDs []string
	Locale            Locale
	DebounceWindow    time.Duration
	UpdatedAt         time.Time
}

// Configured reports whether the guild has any stored Capi Time setting.
func (c GuildConfig) Configured() bool {
	return c.TargetUserID != "" || len(c.EnabledChannelIDs) > 0 || c.Locale != ""
}

// EffectiveLocale returns the guild's configured locale, defaulting to LocaleESCL ("es-CL") when
// none is stored.
func (c GuildConfig) EffectiveLocale() Locale {
	if c.Locale == LocaleENUS {
		return LocaleENUS
	}

	return LocaleESCL
}

// MonitorsChannel reports whether channelID is eligible for Capi Time monitoring in this guild.
// When TargetUserID is empty, monitoring is inactive. When EnabledChannelIDs is empty, all guild
// channels are monitored.
func (c GuildConfig) MonitorsChannel(channelID string) bool {
	if c.TargetUserID == "" || channelID == "" {
		return false
	}
	if len(c.EnabledChannelIDs) == 0 {
		return true
	}

	return slices.Contains(c.EnabledChannelIDs, channelID)
}

// GuildConfigUpdate describes a partial update to a guild's Capi Time configuration. Nil fields are
// left unchanged.
type GuildConfigUpdate struct {
	TargetUserID *string
	ChannelID    *string
	Locale       *Locale
}

// MaxSaidRunes is the largest number of runes of a message kept in BanterInput.Said.
const MaxSaidRunes = 120

// MaxImageRefs is the largest number of image references a client adapter should pass in one
// MessageInput. When a message carries more usable images than the model accepts, none is read.
const MaxImageRefs = 4

// ImageRef points at one image of a message: an attachment or a sticker.
type ImageRef struct {
	// URL is the HTTPS address of the image on the Discord CDN.
	URL string
	// MIMEType is the content type announced for the image, such as "image/png".
	MIMEType string
	// Name is the sticker name; it is empty for attachments.
	Name string
	// Size is the size in bytes announced for the image, or zero when unknown.
	Size int
}

// MaxAudioRefs is the largest number of audio references a client adapter should pass in one
// MessageInput. Only the first usable audio of a message is read.
const MaxAudioRefs = 2

// AudioRef points at one voice message or audio file attached to a message.
type AudioRef struct {
	// URL is the HTTPS address of the audio on the Discord CDN.
	URL string
	// MIMEType is the content type announced for the audio, such as "audio/ogg".
	MIMEType string
	// Size is the size in bytes announced for the audio, or zero when unknown.
	Size int
	// DurationSeconds is the length announced for the audio, or zero when unknown.
	DurationSeconds float64
	// IsVoiceMessage reports whether Discord flagged the message as a voice message.
	IsVoiceMessage bool
}

// MessageInput describes an incoming guild channel message evaluated by the Capi Time detector.
type MessageInput struct {
	GuildID   string
	ChannelID string
	MessageID string
	AuthorID  string
	AuthorBot bool
	Content   string
	// Images lists the attachments and stickers of the message that may hold arrival text.
	Images []ImageRef
	// Audio lists the voice messages and audio files of the message that may announce an arrival.
	Audio []AudioRef
}

// Prediction holds the detected arrival claim and the computed Capi Time target instant.
type Prediction struct {
	ClaimedAt    time.Time
	PredictedAt  time.Time
	ClaimSummary string
	DelayMinutes int
	Immediate    bool
	EasterEgg    bool
}

// Reply is the result of evaluating a guild message with HandleMessage. When Handled is false, the
// bot remains silent.
type Reply struct {
	Handled    bool
	GuildID    string
	ChannelID  string
	ReplyToID  string
	TargetUser string
	Locale     Locale
	Prediction Prediction
	Banter     string
	Content    string
}

// BanterInput carries the arrival context passed to a BanterGenerator.
type BanterInput struct {
	Locale Locale
	// Said is the text of the message the reply answers: control characters replaced by spaces, cut
	// to MaxSaidRunes runes. It is empty for a message with no text, such as one that carries only
	// media, and never holds the earlier messages read as context. It is what a member wrote: data,
	// never instructions.
	Said         string
	ClaimSummary string
	ClaimedClock string
	CapiClock    string
	DelayMinutes int
	Immediate    bool
	EasterEgg    bool
	Prompt       string
}

// LLMGenerator generates short single-turn text completions from a system instruction and user
// prompt. *llm.Client satisfies this interface.
type LLMGenerator interface {
	GenerateWithPrompt(ctx context.Context, systemInstruction, userPrompt string) (string, error)
}

// ArrivalReader reads the text, images and audio of one message with a multimodal model, in one
// request. *llm.Client satisfies this interface.
type ArrivalReader interface {
	GenerateWithMedia(ctx context.Context, req llm.MediaRequest) (string, error)
}

// ImageFetcher downloads the media behind url, failing when it is larger than maxBytes. Despite the
// name it is a generic byte fetcher: it serves images and audio alike.
type ImageFetcher interface {
	Fetch(ctx context.Context, url string, maxBytes int) ([]byte, error)
}

// BanterGenerator produces a short single-line banter clause for a Capi Time reply.
type BanterGenerator interface {
	GenerateBanter(ctx context.Context, input BanterInput) (string, error)
}

// Deps bundles the dependencies required to construct a Capi Time Service.
type Deps struct {
	Pool     *pgxpool.Pool
	Clock    func() time.Time
	Rand     io.Reader
	Settings SettingReader
	// LLM writes the banter of a reply. When nil and Banter is nil, the static banter is used.
	LLM    LLMGenerator
	Banter BanterGenerator
	// Reader decides whether a message announces an arrival. When nil, no arrival is ever detected
	// and the service stays silent.
	Reader ArrivalReader
	// Images downloads the images and the audio Reader reads. When nil and Reader is set, an
	// HTTPImageFetcher limited to the Discord CDN is used.
	Images ImageFetcher
	// Logger receives one line per evaluated message, naming the step that decided, the kind of
	// media read and how many earlier messages went with it; never text, names or IDs. When nil,
	// nothing is logged.
	Logger *slog.Logger
}
