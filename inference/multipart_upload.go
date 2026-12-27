package inference

import (
	"bytes"
	"io"
	"math"
	"mime/multipart"
	"strings"

	"go.tnw.sh/freehand/compatibility"
)

type progressReader struct {
	reader io.Reader
	total  int64
	sent   int64
	onRead func(int64, int64)
}

func (r *progressReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 {
		r.sent += int64(n)
		if r.onRead != nil {
			r.onRead(r.sent, r.total)
		}
	}
	return n, err
}

// Keep the encoded fields identical between content-length calculation,
// streaming uploads and in-memory recordings.
type transcriptionForm struct {
	filename, model, language       string
	stream, diarization, standalone bool
	options                         compatibility.TranscriptionOptions
	contract                        compatibility.Contract
}

func (f transcriptionForm) write(mw *multipart.Writer, file io.Reader) error {
	if !f.standalone {
		if err := f.writeFields(mw); err != nil {
			return err
		}
	}
	part, err := mw.CreateFormFile("file", f.filename)
	if err != nil {
		return err
	}
	_, err = io.Copy(part, file)
	return err
}

func (f transcriptionForm) writeFields(mw *multipart.Writer) error {
	contract, options := f.contract, f.options
	if contract.ID == compatibility.NeMoSpeechV1 {
		if f.diarization {
			if err := mw.WriteField("diarization", "true"); err != nil {
				return err
			}
		}
		if err := writeNeMoOptions(mw, options.NeMo); err != nil {
			return err
		}
	}

	if !contract.Capabilities.ServerLoadedModel {
		if err := mw.WriteField("model", f.model); err != nil {
			return err
		}
	}
	if f.language != "" {
		if err := mw.WriteField("language", f.language); err != nil {
			return err
		}
	}
	format := "json"
	if contract.ID == compatibility.NeMoSpeechV1 {
		format = "verbose_json"
	}
	if err := mw.WriteField("response_format", format); err != nil {
		return err
	}
	if f.stream {
		if err := mw.WriteField("stream", "true"); err != nil {
			return err
		}
	}
	return writeTranscriptionOptions(mw, options)
}

func (f transcriptionForm) contentLength(boundary string, size int64) (int64, error) {
	var overhead bytes.Buffer
	mw := multipart.NewWriter(&overhead)
	if err := mw.SetBoundary(boundary); err != nil {
		return 0, err
	}
	if err := f.write(mw, strings.NewReader("")); err != nil {
		return 0, err
	}
	if err := mw.Close(); err != nil {
		return 0, err
	}
	if size > math.MaxInt64-int64(overhead.Len()) {
		return 0, &Error{Kind: "invalid_file", Message: "multipart request size exceeds supported length"}
	}
	return int64(overhead.Len()) + size, nil
}
