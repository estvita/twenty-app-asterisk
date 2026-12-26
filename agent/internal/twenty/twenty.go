// Package twenty talks to the Asterisk app of a Twenty workspace.
package twenty

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/calls"
	"github.com/estvita/twenty-app-asterisk/agent/internal/contexts"
)

const (
	callsPath       = "/asterisk/calls"
	contextsPath    = "/asterisk/contexts"
	recordingsPath  = "/asterisk/recordings"
	timestampHeader = "X-Asterisk-Timestamp"
	SignatureHeader = "X-Asterisk-Signature"
	requestTimeout  = 60 * time.Second
	uploadTimeout   = 15 * time.Minute
	maxResponse     = 1 << 20
)

// Error is a refused or failed request.
type Error struct {
	Status int
	Reason string
}

func (e *Error) Error() string {
	if e.Status == 0 {
		return e.Reason
	}
	return fmt.Sprintf("HTTP %d: %s", e.Status, e.Reason)
}

// Rejected means that this call will never be accepted. Only the app itself answers 400; Twenty uses other statuses,
// such as 422, when the app cannot run.
func (e *Error) Rejected() bool { return e.Status == http.StatusBadRequest }

// OneCall means that the error may concern this call only, so the next one is worth trying.
func (e *Error) OneCall() bool { return e.Rejected() || e.Status >= 500 }

type Client struct {
	url, secret string
	http        *http.Client
	now         func() time.Time
}

func NewClient(url, secret, userAgent string) *Client {
	return &Client{url: url, secret: secret, now: time.Now, http: &http.Client{
		Transport: agentTransport{userAgent},
		// A followed redirect turns the POST into a GET of some page, whose 200 would look like success.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type agentTransport struct{ userAgent string }

func (t agentTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", t.userAgent)
	return http.DefaultTransport.RoundTrip(r)
}

// Sign returns the signature of a request, in either direction: HMAC-SHA256 of "<timestamp>.<path>.<body>". The path keeps a signed body
// from being used on another route.
func Sign(secret, timestamp, path string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "." + path + "."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// maxClockDifference is the same in the app, see src/lib/signature.ts.
const maxClockDifference = 5 * time.Minute

// Verify checks a request that the app signed the same way.
func Verify(secret, path string, header http.Header, body []byte, now time.Time) error {
	timestamp := header.Get(timestampHeader)
	if header.Get(SignatureHeader) == "" {
		return errors.New("no signature: the request is not from Twenty")
	}
	if !hmac.Equal([]byte(Sign(secret, timestamp, path, body)), []byte(header.Get(SignatureHeader))) {
		return errors.New("wrong signature: the secret in config.ini differs from the one in Twenty")
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return errors.New("wrong timestamp")
	}
	if difference := now.Sub(time.Unix(seconds, 0)).Abs(); difference > maxClockDifference {
		return fmt.Errorf("the clocks of this server and of Twenty differ by %s", difference.Round(time.Second))
	}
	return nil
}

// SendCall delivers one call. Sending the same call again is safe: the app recognizes its id.
func (c *Client) SendCall(ctx context.Context, call calls.Call) error {
	// The recording follows on its own; its path on the PBX is of no use to Twenty.
	call.Recording = ""
	var accepted struct {
		ID string `json:"id"`
	}
	if err := c.post(ctx, callsPath, call, &accepted); err != nil {
		return err
	}
	// A wrong address can answer 200 with a web page, so only the call's own id confirms the delivery.
	if accepted.ID != call.ID {
		return errOtherAddress
	}
	return nil
}

// Sync sends the found contexts, if any, and returns the ones set up in Twenty.
func (c *Client) Sync(ctx context.Context, report contexts.Report) (contexts.Answer, error) {
	var answer contexts.Answer
	if err := c.post(ctx, contextsPath, report, &answer); err != nil {
		return answer, err
	}
	if answer.Contexts == nil {
		return answer, errOtherAddress
	}
	return answer, nil
}

type recording struct {
	CallID string `json:"call_id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	// FileID is set when the file is uploaded.
	FileID string `json:"file_id,omitempty"`
}

type upload struct {
	FileID      string `json:"file_id"`
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
}

// SendRecording attaches a file to a delivered call. The file goes straight to the storage of Twenty, at the address
// that the app gives. Sending the same recording again is safe.
func (c *Client) SendRecording(ctx context.Context, callID, name string, file io.Reader, size int64) error {
	message := recording{CallID: callID, Name: name, Size: size}
	target, err := c.recording(ctx, message)
	// Without an address the app does not need the file: it has it already, the call was deleted or recordings are off.
	if err != nil || target == nil {
		return err
	}
	if err := c.upload(ctx, target, file, size); err != nil {
		return err
	}
	message.FileID = target.FileID
	_, err = c.recording(ctx, message)
	return err
}

func (c *Client) recording(ctx context.Context, message recording) (*upload, error) {
	var answer struct {
		ID     string  `json:"id"`
		Upload *upload `json:"upload"`
	}
	if err := c.post(ctx, recordingsPath, message, &answer); err != nil {
		return nil, err
	}
	if answer.ID != message.CallID {
		return nil, errOtherAddress
	}
	return answer.Upload, nil
}

func (c *Client) upload(ctx context.Context, target *upload, file io.Reader, size int64) error {
	ctx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()
	// The address holds a temporary key, so it stays out of the errors.
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target.URL, io.LimitReader(file, size))
	if err != nil {
		return &Error{Reason: "Twenty gave a wrong address for the file"}
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", target.ContentType)
	resp, err := c.http.Do(req)
	if err != nil {
		var failed *url.Error
		if errors.As(err, &failed) {
			err = failed.Err
		}
		return &Error{Reason: "file storage " + req.URL.Host + ": " + err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		answer, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
		return &Error{Reason: fmt.Sprintf("file storage %s: HTTP %d: %s", req.URL.Host, resp.StatusCode, excerpt(answer))}
	}
	return nil
}

var errOtherAddress = &Error{Reason: "the address did not answer as the Asterisk app; check [twenty] url"}

func (c *Client) post(ctx context.Context, path string, message, result any) error {
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	timestamp := strconv.FormatInt(c.now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(timestampHeader, timestamp)
	req.Header.Set(SignatureHeader, Sign(c.secret, timestamp, path, body))
	resp, err := c.http.Do(req)
	if err != nil {
		return &Error{Reason: err.Error()}
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return &Error{Reason: "reading the answer: " + err.Error()}
	}
	if resp.StatusCode != http.StatusOK {
		return &Error{Status: resp.StatusCode, Reason: excerpt(answer)}
	}
	if json.Unmarshal(answer, result) != nil {
		return errOtherAddress
	}
	return nil
}

func excerpt(b []byte) string {
	const limit = 200
	s := string(bytes.Join(bytes.Fields(b), []byte(" ")))
	if len(s) > limit {
		return s[:limit] + "..."
	}
	return s
}
