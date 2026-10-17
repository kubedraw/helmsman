package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/kubedraw/helmsman/backend/shared/api"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"go.uber.org/zap"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Client struct {
	Base, Token string
	HTTP        *http.Client
}

func NewClient(base, token string) (*Client, error) {
	u, e := url.Parse(base)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid HELMSMAN_API_URL")
	}
	loopback := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	allowed := u.Scheme == "https" || (u.Scheme == "http" && loopback)
	if !allowed {
		return nil, errors.New("HTTPS is required except for a loopback development server")
	}
	if token == "" || strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("HELMSMAN_API_TOKEN or HELMSMAN_API_TOKEN_FILE is required")
	}
	return &Client{Base: strings.TrimRight(base, "/"), Token: token, HTTP: &http.Client{Timeout: 75 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) request(ctx context.Context, method, path string, body any, cursor int64) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		encoded, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		reader = strings.NewReader(string(encoded))
	}
	req, e := http.NewRequestWithContext(ctx, method, c.Base+path, reader)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cursor > 0 {
		req.Header.Set("Last-Event-ID", strconv.FormatInt(cursor, 10))
	}
	resp, e := c.HTTP.Do(req)
	if e != nil {
		return nil, e
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer cleanup.Close(resp.Body)
		var envelope api.ErrorResponse
		if e = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&envelope); e == nil && envelope.Error.Message != "" {
			return nil, fmt.Errorf("HTTP %d: %s (request %s)", resp.StatusCode, envelope.Error.Message, envelope.RequestID)
		}
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp, nil
}
func (c *Client) JSON(ctx context.Context, method, path string, body, out any) error {
	resp, e := c.request(ctx, method, path, body, 0)
	if e != nil {
		return e
	}
	defer cleanup.Close(resp.Body)
	if resp.StatusCode == 204 {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
}
func readEvents(reader io.Reader, after *int64, emit func(api.JobEvent) error) error {
	scan := bufio.NewScanner(reader)
	scan.Buffer(make([]byte, 4096), 256<<10)
	var id, data string
	for scan.Scan() {
		line := strings.TrimSuffix(scan.Text(), "\r")
		if line == "" {
			if data != "" {
				var event api.JobEvent
				if e := json.Unmarshal([]byte(data), &event); e != nil {
					return e
				}
				seq, e := strconv.ParseInt(id, 10, 64)
				if e != nil || seq != event.Sequence {
					return errors.New("invalid event sequence")
				}
				if seq > *after {
					if seq != *after+1 {
						return errors.New("missing event sequence")
					}
					if e = emit(event); e != nil {
						return e
					}
					*after = seq
				}
			}
			id = ""
			data = ""
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimPrefix(value, " ")
		switch key {
		case "id":
			id = value
		case "data":
			if data != "" {
				data += "\n"
			}
			data += value
		}
	}
	if e := scan.Err(); e != nil {
		return e
	}
	if data != "" || id != "" {
		return io.ErrUnexpectedEOF
	}
	return nil
}
func terminal(s string) bool {
	return s == "succeeded" || s == "failed" || s == "cancelled" || s == "interrupted"
}
func (c *Client) Watch(ctx context.Context, id string, out io.Writer) error {
	var after int64
	encoder := json.NewEncoder(out)
	for {
		if e := ctx.Err(); e != nil {
			return e
		}
		var job api.Job
		if e := c.JSON(ctx, "GET", "/jobs/"+id, nil, &job); e != nil {
			return e
		}
		resp, e := c.request(ctx, "GET", "/jobs/"+id+"/events", nil, after)
		if e != nil {
			return e
		}
		streamErr := readEvents(resp.Body, &after, func(event api.JobEvent) error { return encoder.Encode(event) })
		cleanup.Close(resp.Body)
		if e = c.JSON(ctx, "GET", "/jobs/"+id, nil, &job); e != nil {
			return e
		}
		if terminal(job.Status) && streamErr == nil {
			if e = encoder.Encode(map[string]string{"job_id": job.ID, "status": job.Status, "result_code": job.ResultCode}); e != nil {
				return e
			}
			if job.Status != "succeeded" {
				return fmt.Errorf("job %s: %s (%s)", id, job.Status, job.ResultCode)
			}
			return nil
		}
		if streamErr != nil && !errors.Is(streamErr, io.ErrUnexpectedEOF) {
			var network net.Error
			if !errors.As(streamErr, &network) {
				return streamErr
			}
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
func (c *Client) Download(ctx context.Context, path, destination string, artifact bool) error {
	resp, e := c.request(ctx, "GET", path, nil, 0)
	if e != nil {
		return e
	}
	defer cleanup.Close(resp.Body)
	expected := resp.Header.Get("X-Artifact-SHA256")
	if artifact {
		b, e := hex.DecodeString(expected)
		if e != nil || len(b) != 32 {
			return errors.New("missing artifact checksum")
		}
	}
	absolute, e := filepath.Abs(destination)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(absolute, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	ok := false
	defer func() {
		cleanup.Close(f)
		if !ok {
			if err := os.Remove(absolute); err != nil && !os.IsNotExist(err) {
				zap.L().Warn("Incomplete download could not be removed")
			}
		}
	}()
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp.Body, (32<<20)+1))
	if e != nil {
		return e
	}
	if n > 32<<20 {
		return errors.New("download exceeds 32 MiB")
	}
	if artifact && hex.EncodeToString(hash.Sum(nil)) != expected {
		return errors.New("artifact checksum mismatch")
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	ok = true
	return nil
}
func requireID(raw string) (string, error) {
	id, e := uuid.Parse(raw)
	if e != nil || id == uuid.Nil {
		return "", errors.New("invalid UUID")
	}
	return id.String(), nil
}
func run(ctx context.Context, c *Client, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: helmsman projects | jobs [project-id] | status ID | simulate PROJECT REVISION | execute PROJECT REVISION | watch ID | cancel ID | download ARTIFACT FILE | logs JOB FILE")
	}
	encode := json.NewEncoder(out)
	encode.SetIndent("", "  ")
	var result any
	switch args[0] {
	case "projects":
		if len(args) != 1 {
			return errors.New("projects takes no arguments")
		}
		if e := c.JSON(ctx, "GET", "/projects", nil, &result); e != nil {
			return e
		}
	case "jobs":
		path := "/jobs"
		if len(args) == 2 {
			id, e := requireID(args[1])
			if e != nil {
				return e
			}
			path += "?project_id=" + url.QueryEscape(id)
		} else if len(args) != 1 {
			return errors.New("jobs [project-id]")
		}
		if e := c.JSON(ctx, "GET", path, nil, &result); e != nil {
			return e
		}
	case "simulate", "execute":
		if len(args) != 3 {
			return errors.New("simulate/execute PROJECT_ID GRAPH_REVISION")
		}
		id, e := requireID(args[1])
		if e != nil {
			return e
		}
		revision, e := strconv.ParseInt(args[2], 10, 64)
		if e != nil || revision < 1 {
			return errors.New("graph revision must be a positive integer")
		}
		mode := "simulation"
		if args[0] == "execute" {
			mode = "execution"
		}
		if e = c.JSON(ctx, "POST", "/jobs", api.CreateJobRequest{ProjectID: id, GraphRevision: revision, Mode: mode, TimeoutSeconds: func() *int { v := 3600; return &v }()}, &result); e != nil {
			return e
		}
	case "status", "cancel", "watch":
		if len(args) != 2 {
			return errors.New("status/cancel/watch JOB_ID")
		}
		id, e := requireID(args[1])
		if e != nil {
			return e
		}
		if args[0] == "watch" {
			return c.Watch(ctx, id, out)
		}
		method, path := "GET", "/jobs/"+id
		if args[0] == "cancel" {
			method = "POST"
			path += "/cancel"
		}
		if e = c.JSON(ctx, method, path, nil, &result); e != nil {
			return e
		}
	case "download", "logs":
		if len(args) != 3 {
			return errors.New("download/logs ID DESTINATION_FILE")
		}
		id, e := requireID(args[1])
		if e != nil {
			return e
		}
		path := "/artifacts/" + id + "/download"
		if args[0] == "logs" {
			path = "/jobs/" + id + "/logs"
		}
		return c.Download(ctx, path, args[2], args[0] == "download")
	default:
		return errors.New("unknown command: " + args[0])
	}
	return encode.Encode(result)
}
func commandMain() int {
	log := logger.NewCLI()
	defer func() { _ = log.Sync() }()
	cfg, err := loadCLIConfig()
	if err != nil {
		log.Error("Invalid CLI configuration", zap.Error(err))
		return 1
	}
	client, err := NewClient(cfg.APIURL, cfg.Token)
	if err != nil {
		log.Error("Cannot initialize CLI", zap.Error(err))
		return 1
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err = run(ctx, client, os.Args[1:], os.Stdout); err != nil {
		log.Error("Command failed", zap.Error(err))
		return 1
	}
	return 0
}

func main() { os.Exit(commandMain()) }
