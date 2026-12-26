package inference

import (
	"bytes"
	"io"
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

func writeFileMultipart(mw *multipart.Writer, filename, model, language string, stream bool, options compatibility.TranscriptionOptions, contract compatibility.Contract, file io.Reader) error {
	if contract.ID == compatibility.NeMoSpeechV1 {
		if err := writeNeMoOptions(mw, options.NeMo); err != nil {
			return err
		}
	}

	if !contract.Capabilities.ServerLoadedModel {
		if err := mw.WriteField("model", model); err != nil {
			return err
		}
	}
	if language != "" {
		if err := mw.WriteField("language", language); err != nil {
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
	if stream {
		if err := mw.WriteField("stream", "true"); err != nil {
			return err
		}
	}
	if err := writeTranscriptionOptions(mw, options); err != nil {
		return err
	}
	part, err := mw.CreateFormFile("file", filename)

	if err != nil {
		return err
	}
	_, err = io.Copy(part, file)
	return err
}

func multipartLength(boundary, filename string, size int64, model, language string, stream bool, options compatibility.TranscriptionOptions, contract compatibility.Contract) (int64, error) {
	var overhead bytes.Buffer
	mw := multipart.NewWriter(&overhead)
	if err := mw.SetBoundary(boundary); err != nil {
		return 0, err
	}
	if err := writeFileMultipart(mw, filename, model, language, stream, options, contract, strings.NewReader("")); err != nil {
		return 0, err
	}
	if err := mw.Close(); err != nil {
		return 0, err
	}
	return int64(overhead.Len()) + size, nil
}
