package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

type codexMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int
		Message string
	} `json:"error,omitempty"`
}

// Each operation owns a process so cancellation also releases pending tool calls.
type codexRPC struct {
	ctx      context.Context
	cancel   context.CancelFunc
	cmd      *exec.Cmd
	in       io.WriteCloser
	encoder  *json.Encoder
	messages chan codexMessage
	readErr  error // read only after messages is closed
	pending  []codexMessage
	nextID   int
}

func (c *CodexClient) connect(ctx context.Context) (*codexRPC, error) {
	if err := os.MkdirAll(c.home, 0700); err != nil {
		return nil, fmt.Errorf("create Codex directory: %w", err)
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := c.command(ctx, "codex", "app-server", "--listen", "stdio://", "-c", `forced_login_method="chatgpt"`, "-c", `model_provider="openai"`)
	cmd.Dir = c.home
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "CODEX_HOME=") && !strings.HasPrefix(entry, "OPENAI_API_KEY=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "CODEX_HOME="+c.home)
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		cancel()
		return nil, fmt.Errorf("start Codex: %w; install the Codex CLI and ensure 'codex' is on PATH", err)
	}
	r := &codexRPC{ctx: ctx, cancel: cancel, cmd: cmd, in: in, encoder: json.NewEncoder(in), messages: make(chan codexMessage, 64)}
	go func() {
		defer close(r.messages)
		scanner := bufio.NewScanner(out)
		scanner.Buffer(make([]byte, 4096), 8<<20)
		for scanner.Scan() {
			var msg codexMessage
			if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
				r.readErr = fmt.Errorf("invalid Codex message: %w", err)
				return
			}
			select {
			case r.messages <- msg:
			case <-ctx.Done():
				return
			}
		}
		r.readErr = scanner.Err()
	}()
	var result json.RawMessage
	err = r.call("initialize", map[string]any{
		"clientInfo":   map[string]string{"name": "skycap", "title": "Skycap", "version": "0.1.0"},
		"capabilities": map[string]bool{"experimentalApi": true},
	}, &result)
	if err == nil {
		err = r.encoder.Encode(map[string]any{"method": "initialized", "params": map[string]any{}})
	}
	if err != nil {
		r.close()
		return nil, err
	}
	return r, nil
}

func (r *codexRPC) close() {
	r.cancel()
	r.in.Close()
	_ = r.cmd.Wait()
}

func (r *codexRPC) receive() (codexMessage, error) {
	select {
	case <-r.ctx.Done():
		return codexMessage{}, r.ctx.Err()
	case msg, ok := <-r.messages:
		if !ok {
			if r.readErr != nil {
				return msg, r.readErr
			}
			return msg, fmt.Errorf("Codex app server disconnected before completion")
		}
		return msg, nil
	}
}

func (r *codexRPC) next() (codexMessage, error) {
	if len(r.pending) > 0 {
		msg := r.pending[0]
		r.pending = r.pending[1:]
		return msg, nil
	}
	return r.receive()
}

func (r *codexRPC) call(method string, params any, result any) error {
	r.nextID++
	id := r.nextID
	if err := r.encoder.Encode(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		msg, err := r.receive()
		if err != nil {
			return err
		}
		if msg.Method != "" && len(msg.ID) > 0 && msg.Method != "item/tool/call" {
			if err := r.reject(msg); err != nil {
				return err
			}
			continue
		}
		if msg.Method != "" || string(msg.ID) != fmt.Sprint(id) {
			r.pending = append(r.pending, msg)
			continue
		}
		if msg.Error != nil {
			return fmt.Errorf("Codex %s: %s", method, msg.Error.Message)
		}
		if err := json.Unmarshal(msg.Result, result); err != nil {
			return fmt.Errorf("Codex %s response: %w", method, err)
		}
		return nil
	}
}

func (r *codexRPC) reject(msg codexMessage) error {
	return r.encoder.Encode(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32601, "message": "Skycap does not support this operation"}})
}
