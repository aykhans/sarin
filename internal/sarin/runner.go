package sarin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/valyala/fasthttp"
	"go.aykhans.me/sarin/internal/helpers"
	"go.aykhans.me/sarin/internal/script"
	"go.aykhans.me/sarin/internal/types"
)

type runtimeLogLevel uint8

const (
	runtimeLogLevelInfo runtimeLogLevel = iota
	runtimeLogLevelError
)

type runtimeLog struct {
	timestamp time.Time
	level     runtimeLogLevel
	text      string
}

type runtimeLogger func(level runtimeLogLevel, text string)

// SplitLogLevels parses a comma-separated log-level string into a deduplicated
// slice of level tokens (surrounding whitespace trimmed, empties dropped). Level
// names are matched case-sensitively, like the other enum options.
func SplitLogLevels(levels string) []string {
	var out []string
	seen := make(map[string]bool)
	for part := range strings.SplitSeq(levels, ",") {
		token := strings.TrimSpace(part)
		if token == "" || seen[token] {
			continue
		}
		seen[token] = true
		out = append(out, token)
	}
	return out
}

// IsInteractiveTerminal reports whether fd is a terminal that can actually be
// drawn on. A pty reports as a terminal even while its size is still zero, and
// Bubble Tea paints into a width x height cell buffer, so a zero dimension
// renders nothing at all.
func IsInteractiveTerminal(fd uintptr) bool {
	if !term.IsTerminal(fd) {
		return false
	}
	width, height, err := term.GetSize(fd)
	return err == nil && width > 0 && height > 0
}

// respLogger logs a single completed response.
type respLogger func(duration time.Duration, resp *fasthttp.Response)

func noopLog(runtimeLogLevel, string)               {}
func noopRespLog(time.Duration, *fasthttp.Response) {}

// gateSendLog wraps emit with level filtering decided once from the enabled
// levels. It stays general (any level filters correctly) while avoiding a
// per-log check when both levels are on and any work at all when both are off.
func gateSendLog(logInfo, logError bool, emit func(level runtimeLogLevel, text string)) runtimeLogger {
	switch {
	case logInfo && logError:
		return emit
	case logInfo:
		return func(level runtimeLogLevel, text string) {
			if level == runtimeLogLevelInfo {
				emit(level, text)
			}
		}
	case logError:
		return func(level runtimeLogLevel, text string) {
			if level == runtimeLogLevelError {
				emit(level, text)
			}
		}
	default:
		return noopLog
	}
}

// respBodySnippetLen bounds how many bytes of the body the compact (TUI)
// rendering shows.
const respBodySnippetLen = 100

// formatRuntimeLogLine renders a runtime log as a plain (unstyled) line for
// stderr output. ANSI styling is left to the TUI.
func formatRuntimeLogLine(timestamp time.Time, level runtimeLogLevel, text string) string {
	levelStr := "ERROR"
	if level == runtimeLogLevelInfo {
		levelStr = "INFO"
	}
	return "[" + timestamp.Format("15:04:05") + "] " + levelStr + ": " + text
}

// respToLog renders a response as a compact one-line summary for the TUI log box
// (the "[time] INFO:" prefix is added by the TUI).
func respToLog(duration time.Duration, resp *fasthttp.Response) string {
	var sb strings.Builder
	sb.WriteString(statusCodeToString(resp.StatusCode()))
	sb.WriteString(" ")
	sb.WriteString(Duration(duration).String())
	if snippet := bodySnippet(resp.Body(), respBodySnippetLen); snippet != "" {
		sb.WriteString(" | ")
		sb.WriteString(snippet)
	}
	return sb.String()
}

type respLogEntry struct {
	Status   int                 `json:"status"`
	Duration string              `json:"duration"`
	Headers  map[string][]string `json:"headers,omitempty"`
	Body     string              `json:"body,omitempty"`
}

// respToLogJSON renders a response as a single, self-contained JSON line so the
// stderr stream stays valid NDJSON (pipeable to jq or any consumer).
func respToLogJSON(duration time.Duration, resp *fasthttp.Response) string {
	entry := respLogEntry{
		Status:   resp.StatusCode(),
		Duration: Duration(duration).String(),
		Headers:  collectRespHeaders(resp),
		Body:     string(resp.Body()),
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return `{"error":"failed to marshal response log"}`
	}
	return string(data)
}

func collectRespHeaders(resp *fasthttp.Response) map[string][]string {
	headers := make(map[string][]string)
	for key, value := range resp.Header.All() {
		k := string(key)
		headers[k] = append(headers[k], string(value))
	}
	return headers
}

// bodySnippet returns the first maxLen bytes of body collapsed onto a single
// line (control characters replaced with spaces), with an ellipsis when truncated.
func bodySnippet(body []byte, maxLen int) string {
	if len(body) == 0 {
		return ""
	}

	truncated := false
	if len(body) > maxLen {
		body = body[:maxLen]
		truncated = true
	}

	s := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, string(body))

	if truncated {
		s += "..."
	}
	return s
}

type sarin struct {
	workers        uint
	requestURL     *url.URL
	methods        []string
	params         types.Params
	headers        types.Headers
	cookies        types.Cookies
	bodies         []string
	totalRequests  *uint64
	totalDuration  *time.Duration
	timeout        time.Duration
	showProgress   bool
	skipCertVerify bool
	values         []string
	collectStats   bool
	dryRun         bool
	logInfo        bool
	logError       bool
	logFile        string

	// jobsCtx ends the run, either when the duration expires or on Ctrl+C.
	jobsCtx context.Context //nolint:containedctx

	hostClients       []*fasthttp.HostClient
	scriptHTTPClients []*scriptHTTPClient
	responses         *SarinResponseData
	fileCache         *FileCache
	scriptChain       *script.Chain
}

// NewSarin creates a new sarin instance for load testing.
// It can return the following errors:
//   - errProxyNoContextDialer
func NewSarin(
	ctx context.Context,
	methods []string,
	requestURL *url.URL,
	timeout time.Duration,
	workers uint,
	totalRequests *uint64,
	totalDuration *time.Duration,
	showProgress bool,
	skipCertVerify bool,
	maxResponseBody uint64,
	params types.Params,
	headers types.Headers,
	cookies types.Cookies,
	bodies []string,
	proxies types.Proxies,
	values []string,
	collectStats bool,
	dryRun bool,
	logLevel string,
	logFile string,
	luaSources []*script.Source,
	jsSources []*script.Source,
) (*sarin, error) {
	if workers == 0 {
		workers = 1
	}

	// Resolve which log levels are enabled once, up front.
	var logInfo, logError bool
	for _, level := range SplitLogLevels(logLevel) {
		switch level {
		case "info":
			logInfo = true
		case "error":
			logError = true
		}
	}

	proxyURLs := make([]url.URL, len(proxies))
	for i, proxy := range proxies {
		proxyURLs[i] = url.URL(proxy)
	}

	hostClients, err := NewHostClients(ctx, timeout, proxyURLs, workers, requestURL, skipCertVerify, maxResponseBody)
	if err != nil {
		return nil, err
	}

	scriptChain := script.NewChain(luaSources, jsSources)

	var scriptHTTPClients []*scriptHTTPClient
	if !scriptChain.IsEmpty() {
		scriptHTTPClients, err = newScriptHTTPClients(ctx, proxyURLs, workers, maxResponseBody)
		if err != nil {
			return nil, err
		}
	}

	srn := &sarin{
		jobsCtx:           ctx,
		workers:           workers,
		requestURL:        requestURL,
		methods:           methods,
		params:            params,
		headers:           headers,
		cookies:           cookies,
		bodies:            bodies,
		totalRequests:     totalRequests,
		totalDuration:     totalDuration,
		timeout:           timeout,
		showProgress:      showProgress,
		skipCertVerify:    skipCertVerify,
		values:            values,
		collectStats:      collectStats,
		dryRun:            dryRun,
		logInfo:           logInfo,
		logError:          logError,
		logFile:           logFile,
		hostClients:       hostClients,
		scriptHTTPClients: scriptHTTPClients,
		fileCache:         NewFileCache(ctx, time.Second*30),
		scriptChain:       scriptChain,
	}

	if collectStats {
		srn.responses = NewSarinResponseData(uint32(100))
	}

	return srn, nil
}

func (s sarin) GetResponses() *SarinResponseData {
	return s.responses
}

// Start runs the load test until every request is sent or the run is stopped.
// It can return the following errors:
//   - *fs.PathError, when the log file cannot be opened
//   - script.ChainError, when a script's top-level code fails while the workers' copies are set up
//   - LogWriteError, when a runtime log line could not be written, the run itself finished
func (s sarin) Start(stopCtrl *StopController) error {
	var workersWG sync.WaitGroup

	var counter atomic.Uint64

	totalRequests := uint64(0)
	if s.totalRequests != nil {
		totalRequests = *s.totalRequests
	}
	jobs := newJobSource(s.jobsCtx, totalRequests)

	// A background job would get SIGTTOU from the TUI, so it runs without one.
	onTerminal := IsInteractiveTerminal(os.Stdout.Fd()) && isForeground(os.Stdout.Fd()) && isForeground(os.Stdin.Fd())
	// The progress bar needs an interactive terminal to render.
	showProgressBar := s.showProgress && onTerminal
	// The bubbletea TUI hosts the bar and/or the live log box, so it runs whenever
	// either has something to show: the bar, or logs that would land in the box
	// (i.e. logs are enabled and not redirected to a file).
	runTUI := showProgressBar || (onTerminal && (s.logInfo || s.logError) && s.logFile == "")

	// Open the log file up front, before anything starts, so a bad path stops nothing midway.
	var logFile *os.File
	if s.logFile != "" {
		f, err := os.OpenFile(s.logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		defer f.Close() //nolint:errcheck
		logFile = f
	}

	var (
		streamCtx     context.Context
		streamCancel  context.CancelFunc
		streamCh      chan struct{}
		tuiLogChannel chan runtimeLog
	)
	if runTUI {
		streamCtx, streamCancel = context.WithCancel(context.Background())
		defer streamCancel()
		streamCh = make(chan struct{})
		tuiLogChannel = make(chan runtimeLog, s.workers)
	}

	// Route logs: to the file if given, else to the TUI log box while it runs,
	// otherwise to stderr.
	var (
		sendLog     runtimeLogger
		sendRespLog respLogger
		logOut      *logWriter
	)
	switch {
	case logFile != nil:
		sendLog, sendRespLog, logOut = s.newWriterLog(logFile)
	case runTUI:
		sendLog, sendRespLog = s.newChannelLog(tuiLogChannel)
	default:
		sendLog, sendRespLog, logOut = s.newWriterLog(os.Stderr)
	}

	// Every worker's scripts are set up before any request, so a failure sends nothing.
	transformers, err := s.newTransformers()
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}

	// The deadline is a graceful stop, so one Ctrl+C after it forces the exit.
	if s.totalDuration != nil {
		durationTimer := time.AfterFunc(*s.totalDuration, stopCtrl.stopGracefully)
		defer durationTimer.Stop()
	}

	// Start workers
	s.startWorkers(&workersWG, transformers, jobs, &counter, sendLog, sendRespLog)

	if runTUI {
		go s.streamProgress(streamCtx, stopCtrl, streamCh, totalRequests, &counter, tuiLogChannel, showProgressBar)
	}

	// Wait until all workers stopped
	workersWG.Wait()
	if tuiLogChannel != nil {
		close(tuiLogChannel)
	}

	if runTUI {
		// Stop the progress streaming
		streamCancel()
		// Wait until progress streaming has completely stopped
		<-streamCh
	}

	// A file system may report a failed write only when the file is closed.
	if logFile != nil {
		if err := logFile.Close(); err != nil && logOut.err == nil {
			logOut.err = err
		}
	}
	if logOut != nil && logOut.err != nil {
		return LogWriteError{logOut.err}
	}
	return nil
}

// newWriterLog builds the loggers that write formatted lines to w (a log file or
// stderr). sendLog stays general (it filters by each log's level), while sendRespLog
// only ever emits info, so its decision is baked once into a no-op when off.
func (s sarin) newWriterLog(w io.Writer) (runtimeLogger, respLogger, *logWriter) {
	// log.Logger serializes writes with its own mutex, so concurrent workers
	// won't interleave lines.
	out := &logWriter{w: w}
	logger := log.New(out, "", 0)

	sendLog := gateSendLog(s.logInfo, s.logError, func(level runtimeLogLevel, text string) {
		logger.Println(formatRuntimeLogLine(time.Now(), level, helpers.SingleLine(text)))
	})

	var sendRespLog respLogger = noopRespLog
	if s.logInfo {
		sendRespLog = func(duration time.Duration, resp *fasthttp.Response) {
			logger.Println(formatRuntimeLogLine(time.Now(), runtimeLogLevelInfo, respToLogJSON(duration, resp)))
		}
	}

	return sendLog, sendRespLog, out
}

// logWriter saves the first failed write and skips all writes after it.
// The logger never calls Write from two goroutines at once, so err needs no lock.
type logWriter struct {
	w   io.Writer
	err error
}

func (lw *logWriter) Write(p []byte) (int, error) {
	if lw.err != nil {
		return len(p), nil
	}

	n, err := lw.w.Write(p)
	if err != nil {
		lw.err = err
	}

	return n, err
}

// newChannelLog builds the loggers that feed the TUI log box through ch, with the
// same gating as newWriterLog.
func (s sarin) newChannelLog(ch chan<- runtimeLog) (runtimeLogger, respLogger) {
	sendLog := gateSendLog(s.logInfo, s.logError, func(level runtimeLogLevel, text string) {
		ch <- runtimeLog{timestamp: time.Now(), level: level, text: helpers.SingleLine(text)}
	})

	var sendRespLog respLogger = noopRespLog
	if s.logInfo {
		sendRespLog = func(duration time.Duration, resp *fasthttp.Response) {
			ch <- runtimeLog{timestamp: time.Now(), level: runtimeLogLevelInfo, text: respToLog(duration, resp)}
		}
	}

	return sendLog, sendRespLog
}

// startWorkers starts one worker per transformer, or s.workers workers when there are no scripts.
func (s sarin) startWorkers(wg *sync.WaitGroup, transformers []*script.Transformer, jobs *jobSource, counter *atomic.Uint64, sendLog runtimeLogger, sendRespLog respLogger) {
	for i := range s.workers {
		var transformer *script.Transformer
		if transformers != nil {
			transformer = transformers[i]
		}
		wg.Go(func() {
			s.Worker(transformer, jobs, counter, sendLog, sendRespLog)
		})
	}
}

// newTransformers creates one script transformer per worker in parallel, nil without scripts.
// Each runs the scripts' top-level code, which can fail even though validation passed.
// It can return the following errors:
//   - script.ChainError, the first worker's
//   - context.Canceled, when the run is stopped during the setup
func (s sarin) newTransformers() ([]*script.Transformer, error) {
	if s.scriptChain.IsEmpty() {
		return nil, nil
	}

	transformers := make([]*script.Transformer, s.workers)
	// One goroutine per CPU takes builds one at a time, so a stop or a failure skips the ones not started yet.
	var (
		wg       sync.WaitGroup
		next     atomic.Int64
		failed   atomic.Bool
		firstErr error
		errOnce  sync.Once
	)
	for range min(runtime.GOMAXPROCS(0), len(transformers)) {
		wg.Go(func() {
			for !failed.Load() && s.jobsCtx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= len(transformers) {
					return
				}
				transformer, err := s.scriptChain.NewTransformer()
				if err != nil {
					// Every worker runs the same scripts, so the first error says it all.
					errOnce.Do(func() { firstErr = err })
					failed.Store(true)
					return
				}
				transformers[i] = transformer
			}
		})
	}
	wg.Wait()

	err := firstErr
	if err == nil {
		err = s.jobsCtx.Err()
	}
	if err != nil {
		for _, transformer := range transformers {
			if transformer != nil {
				transformer.Close()
			}
		}
		return nil, err
	}
	return transformers, nil
}
