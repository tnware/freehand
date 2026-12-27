package inference

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/diarization"
	"go.tnw.sh/freehand/modelprofile"
)

// DiarizationRequest sends one file to an explicitly selected standalone
// diarizer. RecordingID is a local correlation key, not sent to the server.
// Reader has the same borrowing and cancellation contract as TranscribeFile.
type DiarizationRequest struct {
	Endpoint             Endpoint
	CompatibilityProfile compatibility.ID
	ModelProfile         modelprofile.ID
	RecordingID          string
	Filename             string
	Size                 int64
	Reader               io.Reader `json:"-"`
}

// DiarizeFile measures speaker activity without transcription. It does not
// call TranscribeFile. An integrated ASR server need not offer this route.
func (c *Client) DiarizeFile(ctx context.Context, input DiarizationRequest) (diarization.Activity, error) {
	var activity diarization.Activity
	selected, err := input.Endpoint.snapshot()
	if err != nil {
		return activity, err
	}
	contract, err := modelprofile.Resolve(input.ModelProfile, input.CompatibilityProfile, compatibility.Diarization)
	if err != nil {
		return activity, &Error{Kind: "invalid_settings", Message: "choose a supported standalone diarization profile"}
	}
	activity.RecordingID = input.RecordingID
	if activity.Validate() != nil {
		return diarization.Activity{}, &Error{Kind: "invalid_settings", Message: "invalid recording ID"}
	}
	form := transcriptionForm{filename: input.Filename, contract: contract.Backend, standalone: true}
	err = c.uploadFile(ctx, selected, form, input.Reader, input.Size, FileTranscriptionCallbacks{}, func(resp *http.Response) error {
		data, err := readSpeakerBody(ctx, resp.Body)
		if err != nil {
			return err
		}
		var response struct {
			Segments nemoUnits `json:"segments"`
		}
		if json.Unmarshal(data, &response) != nil || response.Segments == nil {
			return invalidSpeakerResponse()
		}
		for _, segment := range response.Segments {
			span, err := segment.span()
			if err != nil || span == nil || segment.Speaker < 1 || segment.Speaker > 4 {
				return invalidSpeakerResponse()
			}
			activity.Intervals = append(activity.Intervals, diarization.Interval{SpeakerID: strconv.Itoa(segment.Speaker), Span: *span})
		}
		if activity.Validate() != nil {
			return invalidSpeakerResponse()
		}
		return nil
	})
	if err != nil {
		return diarization.Activity{}, err
	}
	return activity, nil
}

func invalidSpeakerResponse() error {
	return &Error{Kind: "malformed_response", Message: "invalid speaker data in response"}
}

func readSpeakerBody(ctx context.Context, r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxFileResponse+1))
	if err != nil {
		return nil, responseFailure(err, ctx, "speaker analysis", "speaker response could not be read")
	}
	if len(b) > maxFileResponse {
		return nil, &Error{Kind: "response_too_large", Message: "speaker response is too large"}
	}
	return b, nil
}

type nemoUnit struct {
	Word    string   `json:"word"`
	Start   *float64 `json:"start"`
	End     *float64 `json:"end"`
	Speaker int      `json:"speaker"`
}

type nemoUnits []nemoUnit

// Bound record count during decoding, including arrays of tiny empty objects.
func (items *nemoUnits) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	if d.PeekKind() != '[' {
		return errors.New("expected speaker array")
	}
	if _, err := d.ReadToken(); err != nil {
		return err
	}
	*items = nemoUnits{}
	for d.PeekKind() != ']' {
		if len(*items) >= diarization.MaxUnits {
			return errors.New("too many speaker items")
		}
		var item nemoUnit
		if err := json.UnmarshalDecode(d, &item); err != nil {
			return err
		}
		*items = append(*items, item)
	}
	_, err := d.ReadToken()
	return err
}

func (u nemoUnit) span() (*diarization.Span, error) {
	if u.Start == nil && u.End == nil {
		return nil, nil
	}
	if u.Start == nil || u.End == nil || *u.Start < 0 || *u.End < *u.Start {
		return nil, invalidSpeakerResponse()
	}
	// Zero-width tokens (such as punctuation) do not measure a time range.
	if *u.Start == *u.End {
		return nil, nil
	}
	return &diarization.Span{Start: *u.Start, End: *u.End}, nil
}

func readSpeakerTranscript(ctx context.Context, r io.Reader, profile modelprofile.ID, key string) (TranscriptionResult, error) {
	b, err := readSpeakerBody(ctx, r)
	if err != nil {
		return TranscriptionResult{}, err
	}
	result, err := decodeTranscriptionJSON(b, key)
	if err != nil {
		return TranscriptionResult{}, err
	}
	var response struct {
		Words nemoUnits `json:"words"`
	}
	if json.Unmarshal(b, &response) != nil {
		return TranscriptionResult{}, invalidSpeakerResponse()
	}
	source := diarization.Transcript{Text: strings.TrimSpace(result.Text)}
	if profile == modelprofile.Nemotron35 {
		source.Text, _ = modelprofile.StripNemotronLanguageTag(source.Text)
	}
	for _, word := range response.Words {
		if key != "" && strings.Contains(word.Word, key) {
			return TranscriptionResult{}, &Error{Kind: "credential_reflection", Message: "transcription response rejected"}
		}
		span, err := word.span()
		if err != nil || word.Speaker < 0 || word.Speaker > 8 || strings.TrimSpace(word.Word) == "" {
			return TranscriptionResult{}, invalidSpeakerResponse()
		}
		u := diarization.Unit{Text: word.Word, Timing: span}
		if word.Speaker > 0 {
			u.SpeakerID = strconv.Itoa(word.Speaker)
		}
		source.Words = append(source.Words, u)
	}
	if source.Text == "" || len(source.Words) == 0 {
		return result, nil
	}
	grouped, err := diarization.Group(source)
	if err != nil {
		if errors.Is(err, diarization.ErrTextMismatch) {
			return result, nil
		}
		return TranscriptionResult{}, invalidSpeakerResponse()
	}
	if len(grouped.Speakers) > 0 {
		result.Diarization = &grouped
	}
	return result, nil
}
