package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"
)

// OllamaClient talks to the Ollama server on this computer.
type OllamaClient struct {
	Base string
	hc   *http.Client
	// window is the one a look at a picture asks for with a model, 0 for Ollama's usual one (OllamaMonitor.lookIn).
	window func(model string) int
	// queue keeps count of what goes on in it (ollama_queue.go); nil for a client nobody keeps count of.
	queue *ollamaQueue
}

var sharedTransport = &http.Transport{
	Proxy:               nil, // local and LAN traffic only; never via a system proxy
	DialContext:         (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	MaxIdleConns:        64,
	MaxIdleConnsPerHost: 16,
	IdleConnTimeout:     90 * time.Second,
}

func NewOllamaClient(base string) *OllamaClient {
	return &OllamaClient{Base: normalizeOllamaURL(base), hc: &http.Client{Transport: countedTransport{sharedTransport}}}
}

func normalizeOllamaURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		s = os.Getenv("OLLAMA_HOST")
	}
	if s == "" {
		return "http://127.0.0.1:" + ollamaPort()
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "http://127.0.0.1:" + ollamaPort()
	}
	host, port := u.Hostname(), u.Port()
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = ollamaPort()
	}
	return u.Scheme + "://" + net.JoinHostPort(host, port)
}

type ChatMessage struct {
	Role     string `json:"role"`
	Content  string `json:"content"`
	Thinking string `json:"thinking,omitempty"`
	// Images are the pictures a message of yours goes with to an Ollama model that sees (Dec 2,
	// ollama_pictures.go): base64 JPEGs, as Ollama's chat takes them. A network step carries them
	// only to a computer whose Chimera says it can ("images" in chimeraCan): an older one would
	// drop them and answer blind. Behind a pointer, so messages can still be compared.
	Images *pictureData `json:"images,omitempty"`

	// For an engine with tools only (engineHistory), never sent over the network. A
	// pointer, so messages can still be compared.
	extra *engineExtra
}

// pictureData is a message's pictures as Ollama's chat takes them: base64, one string each.
type pictureData []string

// imageCount is how many pictures a message carries.
func (m ChatMessage) imageCount() int {
	if m.Images == nil {
		return 0
	}
	return len(*m.Images)
}

// engineExtra is what an engine with tools is sent of a message besides its words: a
// reply's tool rounds before its answer, or the line on the room left that a message
// of yours was first sent with, and the pictures shown with it to an engine that sees
// (their records: engines.go's request reads the copies kept with the chat).
type engineExtra struct {
	rounds   []ToolRound
	room     string
	pictures []SentPicture
}

func (m ChatMessage) pictures() []SentPicture {
	if m.extra == nil {
		return nil
	}
	return m.extra.pictures
}

func (m ChatMessage) toolRounds() []ToolRound {
	if m.extra == nil {
		return nil
	}
	return m.extra.rounds
}

func (m ChatMessage) roomLine() string {
	if m.extra == nil {
		return ""
	}
	return m.extra.room
}

type ChatStats struct {
	PromptEvalCount    int    `json:"prompt_eval_count"`
	EvalCount          int    `json:"eval_count"`
	TotalDuration      int64  `json:"total_duration"`
	LoadDuration       int64  `json:"load_duration"`
	PromptEvalDuration int64  `json:"prompt_eval_duration"`
	EvalDuration       int64  `json:"eval_duration"`
	DoneReason         string `json:"done_reason,omitempty"`
	// It was stopped since it went round in circles (job_circles.go); done_reason is "length" then.
	Circles bool `json:"circles,omitempty"`
	// How long the model stood still meanwhile for its computer's own person (yours.go), in the times above.
	HeldMS int64 `json:"held_ms,omitempty"`

	beside bool // Ollama had others to answer at the same time, so its speed isn't what the model does alone (ollama_queue.go)
}

func (s ChatStats) TokPerSec() float64 {
	if s.EvalDuration <= 0 || s.EvalCount <= 0 {
		return 0
	}
	return round1(float64(s.EvalCount) / (float64(s.EvalDuration) / 1e9))
}

type ollamaTag struct {
	Name    string `json:"name"`
	Model   string `json:"model"`
	Size    int64  `json:"size"`
	Digest  string `json:"digest"`
	Details struct {
		Family            string `json:"family"`
		ParameterSize     string `json:"parameter_size"`
		QuantizationLevel string `json:"quantization_level"`
	} `json:"details"`
	// Given for a model that runs on a server elsewhere, a cloud model say: what it's called there, and the server.
	RemoteModel string `json:"remote_model"`
	RemoteHost  string `json:"remote_host"`
}

type ollamaShow struct {
	Capabilities []string       `json:"capabilities"`
	ModelInfo    map[string]any `json:"model_info"`
	Modelfile    string         `json:"modelfile"`
	Details      struct {
		Format string `json:"format"` // "gguf", or "safetensors" for one that runs on MLX
	} `json:"details"`
	// Thinking is how the model's thinking can be set, as newer Ollamas (0.40.21) say:
	// its values (false for off, true for on, or a level such as "low" or "max") and the
	// one it uses when asked nothing.
	Thinking *struct {
		Values  []any `json:"values"`
		Default any   `json:"default"`
	} `json:"thinking"`
}

type ollamaPS struct {
	Name     string `json:"name"`
	Model    string `json:"model"`
	Size     int64  `json:"size"`
	SizeVRAM int64  `json:"size_vram"`
	Digest   string `json:"digest"`
	Context  int    `json:"context_length,omitempty"` // the window it's loaded with (newer Ollamas say)
}

func (c *OllamaClient) getJSON(ctx context.Context, path string, out any) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", c.Base+path, nil)
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return readOllamaError(resp)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *OllamaClient) postJSON(ctx context.Context, path string, in, out any) error {
	b, _ := json.Marshal(in)
	req, _ := http.NewRequestWithContext(ctx, "POST", c.Base+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return readOllamaError(resp)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func readOllamaError(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil && e.Error != "" {
		return errors.New(e.Error)
	}
	return fmt.Errorf("Ollama returned %s", resp.Status)
}

// ollamaRefusal is an error Ollama itself sent back when asked to run a model,
// as opposed to Ollama not answering at all.
type ollamaRefusal struct{ msg string }

func (e *ollamaRefusal) Error() string { return e.msg }

// TryRun asks Ollama to load model, write one token and unload it again. It
// tells "Ollama answers" apart from "Ollama can run a model": a half-finished
// install answers every other call but fails here, for example with
// "llama-server binary not found". Ollama failing the request (status 500) is
// an *ollamaRefusal; anything else (no answer, model gone, busy) proves nothing.
func (c *OllamaClient) TryRun(ctx context.Context, model string) error {
	// (With a small window: its usual one, made for each of the answers it gives at once, took 77 GB for the smallest model of
	// all on a Mac where that was 128K and four, and pushed everything else out. Dec 28 2026.)
	b, _ := json.Marshal(map[string]any{"model": model, "prompt": "Hi", "stream": false, "keep_alive": "0s",
		"options": map[string]any{"num_predict": 1, "num_ctx": minCtx}})
	req, _ := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/generate", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	ask := c.queue.begin(ctx, nil, model, map[string]any{"num_ctx": minCtx})
	defer c.queue.over(ctx, ask, 0)
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	c.queue.answers(ask)
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	case http.StatusInternalServerError:
		return &ollamaRefusal{readOllamaError(resp).Error()}
	default:
		return readOllamaError(resp)
	}
}

func (c *OllamaClient) Version(ctx context.Context) (string, error) {
	var v struct {
		Version string `json:"version"`
	}
	err := c.getJSON(ctx, "/api/version", &v)
	return v.Version, err
}

func (c *OllamaClient) Tags(ctx context.Context) ([]ollamaTag, error) {
	var v struct {
		Models []ollamaTag `json:"models"`
	}
	err := c.getJSON(ctx, "/api/tags", &v)
	return v.Models, err
}

func (c *OllamaClient) Show(ctx context.Context, model string) (ollamaShow, error) {
	var v ollamaShow
	err := c.postJSON(ctx, "/api/show", map[string]any{"model": model}, &v)
	return v, err
}

func (c *OllamaClient) PS(ctx context.Context) ([]ollamaPS, error) {
	var v struct {
		Models []ollamaPS `json:"models"`
	}
	err := c.getJSON(ctx, "/api/ps", &v)
	return v.Models, err
}

// Unload frees a model's memory right away.
func (c *OllamaClient) Unload(ctx context.Context, model string) error {
	return c.postJSON(ctx, "/api/generate", map[string]any{"model": model, "keep_alive": 0, "stream": false}, nil)
}

// ChatPlain asks for one whole answer with thinking off (a chat's summary when it's compacted).
// A model that can't be told about thinking is asked again without it.
func (c *OllamaClient) ChatPlain(ctx context.Context, model string, msgs []ChatMessage, options map[string]any) (string, error) {
	return c.chatWhole(ctx, model, msgs, options, nil)
}

// ChatJSON is ChatPlain held to a JSON schema (format): a model that can't take one is
// asked again without it, its answer still asked for as JSON by the prompt.
func (c *OllamaClient) ChatJSON(ctx context.Context, model string, msgs []ChatMessage, options map[string]any, format json.RawMessage) (string, error) {
	return c.chatWhole(ctx, model, msgs, options, format)
}

func (c *OllamaClient) chatWhole(ctx context.Context, model string, msgs []ChatMessage, options map[string]any, format json.RawMessage) (string, error) {
	clean := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		clean = append(clean, map[string]any{"role": m.Role, "content": m.Content})
	}
	body := map[string]any{"model": model, "stream": false, "think": false, "keep_alive": "5m", "messages": clean}
	if len(options) > 0 {
		body["options"] = options
	}
	if len(format) > 0 && string(format) != "null" {
		body["format"] = format
	}
	ask := c.queue.begin(ctx, nil, model, options)
	defer c.queue.over(ctx, ask, 0)
	for try := 0; try < 3; try++ {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/chat", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.hc.Do(req)
		if err != nil {
			return "", err
		}
		c.queue.answers(ask)
		if resp.StatusCode != 200 {
			err := readOllamaError(resp)
			resp.Body.Close()
			if _, had := body["think"]; had && strings.Contains(strings.ToLower(err.Error()), "think") {
				delete(body, "think")
				continue
			}
			if _, had := body["format"]; had && strings.Contains(strings.ToLower(err.Error()), "format") {
				delete(body, "format")
				continue
			}
			return "", err
		}
		var out struct {
			Message ChatMessage `json:"message"`
			Error   string      `json:"error"`
		}
		err = json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		if err != nil {
			return "", err
		}
		if out.Error != "" {
			return "", errors.New(out.Error)
		}
		return out.Message.Content, nil
	}
	return "", errors.New("Ollama didn't answer")
}

// Delete removes a model from Ollama for good: its name, and its files unless another
// model shares them. (Older Ollamas read "name", newer ones "model".)
// Copy gives a model another name too, in place of the model that has it.
func (c *OllamaClient) Copy(ctx context.Context, from, to string) error {
	b, _ := json.Marshal(map[string]any{"source": from, "destination": to})
	req, _ := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/copy", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return readOllamaError(resp)
	}
	return nil
}

func (c *OllamaClient) Delete(ctx context.Context, model string) error {
	b, _ := json.Marshal(map[string]any{"model": model, "name": model})
	req, _ := http.NewRequestWithContext(ctx, "DELETE", c.Base+"/api/delete", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return readOllamaError(resp)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// ChatStream runs a chat and calls onDelta for each streamed piece.
func (c *OllamaClient) ChatStream(ctx context.Context, model string, msgs []ChatMessage, options map[string]any, format json.RawMessage, onDelta func(content, thinking string)) (ChatStats, error) {
	return c.ChatStreamKeep(ctx, model, msgs, options, format, "15m", onDelta)
}

// ChatStreamKeep is ChatStream with how long Ollama keeps the model loaded
// afterwards ("0s" unloads it as soon as the reply is done).
func (c *OllamaClient) ChatStreamKeep(ctx context.Context, model string, msgs []ChatMessage, options map[string]any, format json.RawMessage, keepAlive string, onDelta func(content, thinking string)) (ChatStats, error) {
	return c.ChatStreamTurn(ctx, model, msgs, chatTurn{Options: options, Format: format, KeepAlive: keepAlive}, onDelta)
}

// chatTurn is how one streamed chat is asked for, besides its messages.
type chatTurn struct {
	Options   map[string]any
	Format    json.RawMessage
	KeepAlive string // how long Ollama keeps the model loaded afterwards ("0s" unloads it)
	// Think is the Thinking choice for a model that thinks (thinkValue): "off", or one of
	// gpt-oss's levels, "low", "medium" or "high". "" leaves the model as it is, which for
	// a model that thinks is thinking.
	Think string
	// NoShift ends the reply once its window is full (done_reason "length"). Without it
	// Ollama drops the start of the chat to make room and goes on writing with the
	// request no longer in view: a reply on the Studio's Ollama 0.40.1 ran to 54,771
	// tokens in a 32K window that way (Nov 28), and with num_ctx 1024 it wrote 2,500.
	NoShift bool
	place   *queuedAsk // the place that was kept for it (ollamaQueue.turn)
}

// thinkValue is what Ollama's think field gets for a Thinking choice, if anything: false
// for "off", a level as it is ("low" to "max", or another a model's Ollama lists:
// thinkWord), nothing for "on" or no choice. A model that won't take it is asked again
// without it (ChatStreamTurn).
func thinkValue(choice string) (any, bool) {
	switch choice {
	case "off":
		return false, true
	case "", "on":
		return nil, false
	}
	if thinkWord(choice) {
		return choice, true
	}
	return nil, false
}

// ChatStreamTurn runs a chat as t says and calls onDelta for each streamed piece. A model
// that can't take a format, or can't be told about thinking, is asked again without it.
func (c *OllamaClient) ChatStreamTurn(ctx context.Context, model string, msgs []ChatMessage, t chatTurn, onDelta func(content, thinking string)) (ChatStats, error) {
	t.place = c.queue.begin(ctx, t.place, model, t.Options)
	st, err := c.chatStream(ctx, model, msgs, t, onDelta)
	st.beside = c.queue.over(ctx, t.place, st.LoadDuration)
	return st, err
}

func (c *OllamaClient) chatStream(ctx context.Context, model string, msgs []ChatMessage, t chatTurn, onDelta func(content, thinking string)) (ChatStats, error) {
	clean := make([]ChatMessage, 0, len(msgs))
	for _, m := range msgs {
		clean = append(clean, ChatMessage{Role: m.Role, Content: m.Content, Images: m.Images})
	}
	body := map[string]any{"model": model, "messages": clean, "stream": true, "keep_alive": t.KeepAlive}
	if len(t.Options) > 0 {
		body["options"] = t.Options
	}
	if len(t.Format) > 0 && string(t.Format) != "null" {
		body["format"] = t.Format
	}
	if v, ok := thinkValue(t.Think); ok {
		body["think"] = v
	}
	if t.NoShift {
		body["shift"] = false // an Ollama from before it ignores it, and shifts as it always did
	}
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/chat", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return ChatStats{}, ollamaGone(err)
	}
	c.queue.answers(t.place)
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		err := readOllamaError(resp)
		low := strings.ToLower(err.Error())
		if _, hasFormat := body["format"]; hasFormat && strings.Contains(low, "format") {
			// Some models don't support structured output; our prompts ask for
			// JSON anyway, so try once more without it.
			t.Format = nil
			return c.chatStream(ctx, model, msgs, t, onDelta)
		}
		if _, had := body["think"]; had && strings.Contains(low, "think") {
			t.Think = ""
			return c.chatStream(ctx, model, msgs, t, onDelta)
		}
		return ChatStats{}, err
	}
	dec := json.NewDecoder(resp.Body)
	var circles circleWatch
	pieces, first := 0, time.Time{}
	for {
		var chunk struct {
			Message ChatMessage `json:"message"`
			Done    bool        `json:"done"`
			Error   string      `json:"error"`
			ChatStats
		}
		if err := dec.Decode(&chunk); err != nil {
			if ctx.Err() != nil {
				return ChatStats{}, ctx.Err()
			}
			return ChatStats{}, ollamaGone(err)
		}
		if chunk.Error != "" {
			return ChatStats{}, errors.New(chunk.Error)
		}
		if chunk.Message.Content != "" || chunk.Message.Thinking != "" {
			onDelta(chunk.Message.Content, chunk.Message.Thinking)
			if pieces++; first.IsZero() {
				first = time.Now()
			}
		}
		if chunk.Done {
			return chunk.ChatStats, nil
		}
		if circles.add(chunk.Message.Content) { // Ollama stops once nobody listens any more
			return ChatStats{EvalCount: pieces, EvalDuration: int64(time.Since(first)), DoneReason: "length", Circles: true}, nil
		}
	}
}

// ollamaGone puts it in words when an Ollama that's asked for a reply isn't there, or goes in the middle.
func ollamaGone(err error) error {
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return errors.New("Ollama isn't running")
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET):
		return errors.New("Ollama ended the reply early")
	}
	return err
}

// Embed turns texts into vectors with an embedding model (Docs, docs.go), each as long as
// the model makes them; a text over the model's window is cut to fit it.
func (c *OllamaClient) Embed(ctx context.Context, model string, inputs []string) ([][]float32, error) {
	var out struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	ask := c.queue.begin(ctx, nil, model, nil)
	defer c.queue.over(ctx, ask, 0)
	err := c.postJSON(ctx, "/api/embed", map[string]any{"model": model, "input": inputs, "truncate": true, "keep_alive": "10m"}, &out)
	if err != nil {
		return nil, err
	}
	if len(out.Embeddings) != len(inputs) {
		return nil, fmt.Errorf("Ollama gave %d vectors for %d texts", len(out.Embeddings), len(inputs))
	}
	return out.Embeddings, nil
}

// ChatImage asks a model about one picture and gives its whole reply. The model
// answers straight off, with no thinking: it's a yes-or-no look, and format holds
// it to that.
func (c *OllamaClient) ChatImage(ctx context.Context, model, system, user string, image []byte, format json.RawMessage) (string, error) {
	return c.ChatImageN(ctx, model, system, user, image, format, 400)
}

// lookWindow is as much as a picture, a question about it and its answer need.
const lookWindow = 8192

// windowNow is the window a model is loaded with (0: it isn't loaded, or Ollama doesn't say).
func (c *OllamaClient) windowNow(ctx context.Context, model string) int {
	ps, err := c.PS(ctx)
	if err != nil {
		return 0
	}
	for _, m := range ps {
		if strings.EqualFold(m.Name, model) || strings.EqualFold(m.Model, model) {
			return m.Context
		}
	}
	return 0
}

// ChatImageN is ChatImage with room for an answer of up to numPredict tokens.
func (c *OllamaClient) ChatImageN(ctx context.Context, model, system, user string, image []byte, format json.RawMessage, numPredict int) (string, error) {
	return c.chatImage(ctx, model, system, user, image, format, map[string]any{"temperature": 0, "num_predict": numPredict})
}

// ChatImageIn is ChatImageN for a model that's at work here: it keeps the window it's loaded with, for with another one Ollama
// would load it anew, and once more for whoever it works for.
func (c *OllamaClient) ChatImageIn(ctx context.Context, model, system, user string, image []byte, numPredict int) (string, error) {
	options := map[string]any{"temperature": 0, "num_predict": numPredict}
	if n := c.windowNow(ctx, model); n >= lookWindow {
		options["num_ctx"] = n
	}
	return c.chatImage(ctx, model, system, user, image, nil, options)
}

func (c *OllamaClient) chatImage(ctx context.Context, model, system, user string, image []byte, format json.RawMessage, options map[string]any) (string, error) {
	if options["num_ctx"] == nil && c.window != nil {
		if n := c.window(model); n > 0 {
			options["num_ctx"] = n
		}
	}
	body := map[string]any{"model": model, "stream": false, "think": false, "keep_alive": "5m",
		"options": options,
		"messages": []map[string]any{{"role": "system", "content": system},
			{"role": "user", "content": user, "images": []string{base64.StdEncoding.EncodeToString(image)}}}}
	if format != nil {
		body["format"] = format // a plain answer otherwise
	}
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/chat", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	ask := c.queue.begin(ctx, nil, model, options)
	defer c.queue.over(ctx, ask, 0)
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", err
	}
	c.queue.answers(ask)
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", readOllamaError(resp)
	}
	var out struct {
		Message ChatMessage `json:"message"`
		Error   string      `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.Error != "" {
		return "", errors.New(out.Error)
	}
	return out.Message.Content, nil
}

type PullProgress struct {
	Status    string `json:"status"`
	Completed int64  `json:"completed"`
	Total     int64  `json:"total"`
}

// Pull downloads a model, reporting progress.
func (c *OllamaClient) Pull(ctx context.Context, model string, onProgress func(PullProgress)) error {
	b, _ := json.Marshal(map[string]any{"model": model, "stream": true})
	req, _ := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/pull", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return readOllamaError(resp)
	}
	dec := json.NewDecoder(resp.Body)
	for {
		var p struct {
			PullProgress
			Error string `json:"error"`
		}
		if err := dec.Decode(&p); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		if p.Error != "" {
			return errors.New(p.Error)
		}
		onProgress(p.PullProgress)
		if p.Status == "success" {
			return nil
		}
	}
}

// ollamaShowFull is what /api/show says about how a model was made: the
// Modelfile (its FROM line names the model file), the prompt template, the
// parameters (one "name value" per line, values in Go syntax) and the licence.
type ollamaShowFull struct {
	Modelfile  string `json:"modelfile"`
	Template   string `json:"template"`
	Parameters string `json:"parameters"`
	License    string `json:"license"`
	System     string `json:"system"`
	Renderer   string `json:"renderer"`
	Parser     string `json:"parser"`
	// TemplateSource says where Template is from (Ollama 0.40): "template", the model's own, or "renderer_parser", a stand-in.
	TemplateSource string         `json:"template_source"`
	ModelInfo      map[string]any `json:"model_info"`
	Details        struct {
		Format string `json:"format"`
	} `json:"details"`
}

func (c *OllamaClient) ShowFull(ctx context.Context, model string) (ollamaShowFull, error) {
	var v ollamaShowFull
	err := c.postJSON(ctx, "/api/show", map[string]any{"model": model}, &v)
	return v, err
}

// HasBlob says whether Ollama already has a file, by its digest ("sha256:…").
func (c *OllamaClient) HasBlob(ctx context.Context, digest string) (bool, error) {
	req, _ := http.NewRequestWithContext(ctx, "HEAD", c.Base+"/api/blobs/"+digest, nil)
	resp, err := c.hc.Do(req)
	if err != nil {
		return false, err
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case 200:
		return true, nil
	case 404:
		return false, nil
	}
	return false, fmt.Errorf("Ollama returned %s", resp.Status)
}

// PushBlob streams a file of size bytes into Ollama, which checks it against
// digest and keeps it for Create.
func (c *OllamaClient) PushBlob(ctx context.Context, digest string, body io.Reader, size int64) error {
	req, _ := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/blobs/"+digest, body)
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200, 201:
		return nil
	case 400:
		return errors.New("the model file that arrived doesn't match its checksum; try again")
	}
	return readOllamaError(resp)
}

// Create makes a model from files already pushed with PushBlob. req is the
// body of Ollama's /api/create (model, files, template, parameters, license).
func (c *OllamaClient) Create(ctx context.Context, req map[string]any, onStatus func(string)) error {
	body := map[string]any{"stream": true}
	for k, v := range req {
		body[k] = v
	}
	b, _ := json.Marshal(body)
	hreq, _ := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/create", bytes.NewReader(b))
	hreq.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(hreq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return readOllamaError(resp)
	}
	dec := json.NewDecoder(resp.Body)
	for {
		var p struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		}
		if err := dec.Decode(&p); err != nil {
			if err == io.EOF {
				return errors.New("Ollama stopped before the model was made")
			}
			return err
		}
		if p.Error != "" {
			return errors.New(p.Error)
		}
		if onStatus != nil && p.Status != "" {
			onStatus(p.Status)
		}
		if p.Status == "success" {
			return nil
		}
	}
}
