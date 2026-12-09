package pi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Update is one native Pi JSONL session event.
type Update map[string]any

type reply struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Command string          `json:"command"`
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   string          `json:"error"`
}

type commandResult struct {
	data json.RawMessage
	err  error
}

type inputAck struct {
	Disposition string `json:"disposition"`
}

type State struct {
	SessionID           string `json:"sessionId"`
	SessionFile         string `json:"sessionFile"`
	IsStreaming         bool   `json:"isStreaming"`
	PendingMessageCount int    `json:"pendingMessageCount"`
}

var (
	ErrCommandRejected = errors.New("pi rejected RPC command")
	ErrPromptAborted   = errors.New("pi execution aborted")
	ErrPromptTruncated = errors.New("pi model output truncated")
	ErrPromptModel     = errors.New("pi model execution failed")
)

type boundedBuffer struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	maxLen int
	redact string
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	text := string(p)
	if b.redact != "" {
		text = strings.ReplaceAll(text, b.redact, "[REDACTED]")
	}
	b.buf.WriteString(text)
	if b.buf.Len() > b.maxLen {
		excess := b.buf.Len() - b.maxLen
		b.buf.Next(excess)
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

// Client manages one unmodified Pi v1.5.2 JSONL RPC child process.
type Client struct {
	cmd      *exec.Cmd
	in       io.WriteCloser
	stderr   *boundedBuffer
	mu       sync.Mutex
	writeMu  sync.Mutex
	promptMu sync.Mutex
	next     int
	pending  map[string]chan reply
	updates  chan Update
	active   bool
	readDone chan struct{}
	done     chan struct{}
	closing  chan struct{}
	once     sync.Once
	session  string
	readErr  error
	waitErr  error
}

// Start launches Pi in native RPC mode bound to the session's durable JSONL history.
func Start(ctx context.Context, cfg Config, existingSessionID string) (*Client, error) {
	env, cliArgs, err := cfg.prepare()
	if err != nil {
		return nil, err
	}
	record, err := prepareSession(cfg.SessionDir, existingSessionID)
	if err != nil {
		return nil, err
	}

	fullArgs := append([]string{"--session", record.File}, cliArgs...)
	var cmd *exec.Cmd
	if cfg.NodeBin != "" && (strings.HasSuffix(cfg.PiEntry, ".js") || strings.HasSuffix(cfg.PiEntry, ".mjs")) {
		cmd = exec.Command(cfg.NodeBin, append([]string{cfg.PiEntry}, fullArgs...)...)
	} else {
		cmd = exec.Command(cfg.PiEntry, fullArgs...)
	}

	cmd.Dir = cfg.WorkDir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderrBuf := &boundedBuffer{maxLen: 8192, redact: cfg.Model.APIKey}
	cmd.Stderr = stderrBuf

	c := &Client{
		cmd:      cmd,
		in:       in,
		stderr:   stderrBuf,
		pending:  map[string]chan reply{},
		updates:  make(chan Update, 2048),
		readDone: make(chan struct{}),
		done:     make(chan struct{}),
		closing:  make(chan struct{}),
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start pi process: %w", err)
	}
	go c.read(out)
	go func() {
		<-c.readDone
		c.waitErr = cmd.Wait()
		close(c.done)
	}()

	startupCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := c.bindSession(startupCtx, cfg.SessionDir, record); err != nil {
		_ = c.Close()
		diag := c.stderr.String()
		if diag != "" {
			return nil, fmt.Errorf("%w (stderr: %s)", err, diag)
		}
		return nil, err
	}
	return c, nil
}

func (c *Client) SessionID() string { return c.session }

func (c *Client) Alive() bool {
	select {
	case <-c.readDone:
		return false
	case <-c.closing:
		return false
	default:
		return true
	}
}

func (c *Client) read(r io.Reader) {
	defer close(c.readDone)
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 65536), 16<<20)
	for scanner.Scan() {
		line := bytes.TrimSuffix(scanner.Bytes(), []byte("\r"))
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if err := c.dispatch(line); err != nil {
			c.readErr = err
			return
		}
	}
	c.readErr = errors.Join(errors.New("pi RPC stream closed"), scanner.Err())
}

func (c *Client) dispatch(data []byte) error {
	var envelope reply
	if json.Unmarshal(data, &envelope) != nil || envelope.Type == "" {
		return errors.New("invalid Pi RPC record")
	}
	if envelope.Type == "response" {
		c.mu.Lock()
		ch := c.pending[envelope.ID]
		c.mu.Unlock()
		if ch != nil {
			select {
			case ch <- envelope:
			default:
			}
		}
		return nil
	}
	if envelope.Type == "extension_ui_request" {
		var req struct {
			Method string `json:"method"`
		}
		if json.Unmarshal(data, &req) == nil {
			switch req.Method {
			case "confirm", "select", "input", "editor":
				// Unattended RPC client cancels interactive TUI dialogs so Pi never blocks.
				_ = c.send(map[string]any{"type": "extension_ui_response", "id": envelope.ID, "cancelled": true})
			}
		}
		return nil
	}
	c.mu.Lock()
	active := c.active
	c.mu.Unlock()
	if !active {
		return nil
	}
	var event Update
	if err := json.Unmarshal(data, &event); err != nil {
		return errors.New("invalid Pi event JSON")
	}
	select {
	case c.updates <- event:
		return nil
	case <-c.closing:
		return errors.New("pi client closing")
	}
}

func (c *Client) send(v any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return json.NewEncoder(c.in).Encode(v)
}

func (c *Client) sendCommand(ctx context.Context, v any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sent := make(chan error, 1)
	go func() { sent <- c.send(v) }()
	select {
	case err := <-sent:
		return err
	case <-ctx.Done():
		return errors.Join(ctx.Err(), c.Close())
	case <-c.closing:
		return errors.New("pi client closing")
	}
}

func (c *Client) call(ctx context.Context, command string, params map[string]any) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.next++
	id := strconv.Itoa(c.next)
	ch := make(chan reply, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	req := map[string]any{"id": id, "type": command}
	for k, v := range params {
		req[k] = v
	}
	if err := c.sendCommand(ctx, req); err != nil {
		return nil, fmt.Errorf("send pi %s: %w", command, err)
	}
	select {
	case r := <-ch:
		if r.Command != command {
			return nil, errors.New("pi response command mismatch")
		}
		if !r.Success {
			return nil, fmt.Errorf("%w (%s): %s", ErrCommandRejected, command, r.Error)
		}
		return r.Data, nil
	case <-c.readDone:
		return nil, c.processFailure()
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.closing:
		return nil, errors.New("pi client closing")
	}
}

func (c *Client) processFailure() error {
	var base error
	select {
	case <-c.done:
		base = errors.Join(c.readErr, c.waitErr)
	default:
		base = c.readErr
	}
	if diag := c.stderr.String(); diag != "" {
		return fmt.Errorf("%w: %s", base, diag)
	}
	return base
}

func (c *Client) GetState(ctx context.Context) (State, error) {
	data, err := c.call(ctx, "get_state", nil)
	var state State
	if err == nil {
		err = json.Unmarshal(data, &state)
	}
	return state, err
}

func (c *Client) ClearQueue(ctx context.Context) error {
	_, err := c.call(ctx, "clear_queue", nil)
	return err
}

func (c *Client) Abort(ctx context.Context) error {
	_ = c.ClearQueue(ctx)
	_, err := c.call(ctx, "abort", nil)
	return err
}

// Steer injects mid-turn user guidance into the active Pi run.
func (c *Client) Steer(ctx context.Context, text string) (string, error) {
	data, err := c.call(ctx, "steer", map[string]any{"message": text})
	if err != nil {
		return "", err
	}
	var ack inputAck
	if json.Unmarshal(data, &ack) != nil {
		return "", errors.New("invalid pi steer ack")
	}
	return ack.Disposition, nil
}

// Prompt sends a user message and streams Pi events until agent_settled.
func (c *Client) Prompt(ctx context.Context, text string, onAccepted func(), onUpdate func(Update)) (string, error) {
	if !c.promptMu.TryLock() {
		return "", errors.New("pi prompt already active")
	}
	defer c.promptMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}

	c.mu.Lock()
	c.active = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.active = false
		c.mu.Unlock()
	}()

	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan commandResult, 1)
	go func() {
		data, err := c.call(reqCtx, "prompt", map[string]any{"message": text})
		result <- commandResult{data, err}
	}()

	return c.waitPrompt(ctx, result, onAccepted, onUpdate)
}

func (c *Client) waitPrompt(ctx context.Context, result <-chan commandResult, onAccepted func(), onUpdate func(Update)) (string, error) {
	accepted, settled, aborted := false, false, false
	lastStop := ""
	lastErrMsg := ""

	for {
		if accepted && settled {
			return promptOutcome(lastStop, aborted, lastErrMsg)
		}
		select {
		case r := <-result:
			if r.err != nil {
				if ctx.Err() != nil {
					return c.cancelPrompt(ctx, onUpdate)
				}
				return "", r.err
			}
			var ack inputAck
			if json.Unmarshal(r.data, &ack) != nil {
				return "", errors.Join(errors.New("invalid pi prompt acknowledgement"), c.Close())
			}
			switch ack.Disposition {
			case "started", "handled":
				if onAccepted != nil {
					onAccepted()
				}
				if ack.Disposition == "handled" {
					return "handled", nil
				}
				accepted = true
			case "queued":
				return "", errors.Join(errors.New("unexpected queued starting prompt"), c.Close())
			default:
				return "", errors.Join(errors.New("unknown pi prompt disposition"), c.Close())
			}
		case u := <-c.updates:
			if onUpdate != nil {
				onUpdate(u)
			}
			if u["type"] == "message_end" {
				if m, ok := u["message"].(map[string]any); ok && m["role"] == "assistant" {
					lastStop, _ = m["stopReason"].(string)
					if em, ok := m["errorMessage"].(string); ok && em != "" {
						lastErrMsg = em
					}
				}
			}
			if u["type"] == "agent_settled" {
				settled = true
				aborted, _ = u["aborted"].(bool)
			}
		case <-ctx.Done():
			return c.cancelPrompt(ctx, onUpdate)
		case <-c.readDone:
			for {
				select {
				case u := <-c.updates:
					if onUpdate != nil {
						onUpdate(u)
					}
				default:
					return "", c.processFailure()
				}
			}
		case <-c.closing:
			return "", errors.New("pi closed during prompt")
		}
	}
}

func promptOutcome(stop string, aborted bool, errMsg string) (string, error) {
	if aborted || stop == "aborted" {
		return "cancelled", ErrPromptAborted
	}
	switch stop {
	case "stop":
		return "end_turn", nil
	case "length":
		return "max_tokens", ErrPromptTruncated
	case "error":
		if errMsg != "" {
			return "", fmt.Errorf("%w: %s", ErrPromptModel, errMsg)
		}
		return "", ErrPromptModel
	default:
		if stop == "" {
			return "end_turn", nil
		}
		return "", fmt.Errorf("pi settled with stopReason=%s", stop)
	}
}

func (c *Client) cancelPrompt(ctx context.Context, onUpdate func(Update)) (string, error) {
	defer func() { _ = c.Close() }()
	abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_ = c.sendCommand(abortCtx, map[string]any{"type": "clear_queue"})
	_ = c.sendCommand(abortCtx, map[string]any{"type": "abort"})
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case u := <-c.updates:
			if onUpdate != nil {
				onUpdate(u)
			}
			if u["type"] == "agent_settled" {
				return "cancelled", ErrPromptAborted
			}
		case <-c.readDone:
			return "cancelled", ErrPromptAborted
		case <-timer.C:
			return "cancelled", ErrPromptAborted
		case <-c.closing:
			return "cancelled", ErrPromptAborted
		}
	}
}

func (c *Client) Close() (result error) {
	c.once.Do(func() {
		close(c.closing)
		if err := c.in.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			result = err
		}
		select {
		case <-c.done:
			return
		default:
		}
		if c.cmd.Process != nil {
			_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGTERM)
		}
		select {
		case <-c.done:
		case <-time.After(2 * time.Second):
			if c.cmd.Process != nil {
				_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
			}
			<-c.done
		}
	})
	return result
}
