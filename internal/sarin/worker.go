package sarin

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/valyala/fasthttp"
	"go.aykhans.me/sarin/internal/script"
)

const dryRunResponseKey = "dry-run"

// statusCodeStrings contains pre-computed string representations for HTTP status codes 100-599.
var statusCodeStrings = func() [500]string {
	var codes [500]string
	for i := range codes {
		codes[i] = strconv.Itoa(i + 100)
	}
	return codes
}()

// statusCodeToString returns a string representation of the HTTP status code.
// Uses a pre-computed table for codes 100-599, falls back to strconv.Itoa for others.
func statusCodeToString(code int) string {
	if i := code - 100; i >= 0 && i < len(statusCodeStrings) {
		return statusCodeStrings[i]
	}
	return strconv.Itoa(code)
}

// responseErrorKey drops the local address, whose port would mint a stats entry per connection.
func responseErrorKey(err error) string {
	if errors.Is(err, fasthttp.ErrBodyTooLarge) {
		return errResponseBodyTooLarge.Error()
	}

	message := err.Error()

	var opErr *net.OpError
	if !errors.As(err, &opErr) || opErr.Source == nil {
		return message
	}

	withoutSource := *opErr
	withoutSource.Source = nil
	return strings.Replace(message, opErr.Error(), withoutSource.Error(), 1)
}

// requestErrorKey keys a generation failure by its source instead of its message.
// A script picks its own URLs and error texts, so the message would mint a new
// stats entry per request. The full message still goes to the runtime log.
func requestErrorKey(err error) string {
	if chainErr, ok := errors.AsType[script.ChainError](err); ok {
		return chainErr.EngineType + " script[" + strconv.Itoa(chainErr.Index) + "] error"
	}
	return "request generation error"
}

func (s sarin) Worker(
	jobs *jobSource,
	counter *atomic.Uint64,
	sendLog runtimeLogger,
	sendRespLog respLogger,
) {
	req := fasthttp.AcquireRequest()
	resp := fasthttp.AcquireResponse()
	defer fasthttp.ReleaseRequest(req)
	defer fasthttp.ReleaseResponse(resp)

	// Create script transformer for this worker (engines are not thread-safe)
	// Scripts are pre-validated in NewSarin, so this should not fail
	var scriptTransformer *script.Transformer
	if !s.scriptChain.IsEmpty() {
		var err error
		scriptTransformer, err = s.scriptChain.NewTransformer()
		if err != nil {
			panic(err)
		}
		defer scriptTransformer.Close()
	}

	nextClientIndex := newClientIndexGenerator(len(s.hostClients))
	bindScriptProxy := s.newScriptProxyBinder(scriptTransformer)

	requestGenerator, isDynamic := NewRequestGenerator(
		s.methods, s.requestURL, s.params, s.headers, s.cookies, s.bodies, s.values, s.fileCache, scriptTransformer,
	)

	if s.dryRun {
		switch {
		case s.collectStats && isDynamic:
			s.workerDryRunStatsWithDynamic(jobs, req, requestGenerator, nextClientIndex, bindScriptProxy, counter, sendLog)
		case s.collectStats && !isDynamic:
			s.workerDryRunStatsWithStatic(jobs, req, requestGenerator, counter, sendLog)
		case !s.collectStats && isDynamic:
			s.workerDryRunNoStatsWithDynamic(jobs, req, requestGenerator, nextClientIndex, bindScriptProxy, counter, sendLog)
		default:
			s.workerDryRunNoStatsWithStatic(jobs, req, requestGenerator, counter, sendLog)
		}
	} else {
		switch {
		case s.collectStats && isDynamic:
			s.workerStatsWithDynamic(jobs, req, resp, requestGenerator, nextClientIndex, bindScriptProxy, counter, sendLog, sendRespLog)
		case s.collectStats && !isDynamic:
			s.workerStatsWithStatic(jobs, req, resp, requestGenerator, nextClientIndex, counter, sendLog, sendRespLog)
		case !s.collectStats && isDynamic:
			s.workerNoStatsWithDynamic(jobs, req, resp, requestGenerator, nextClientIndex, bindScriptProxy, counter, sendLog, sendRespLog)
		default:
			s.workerNoStatsWithStatic(jobs, req, resp, requestGenerator, nextClientIndex, counter, sendLog, sendRespLog)
		}
	}
}

// newScriptProxyBinder returns a func that sends the scripts' http.* calls through proxy i.
func (s sarin) newScriptProxyBinder(scriptTransformer *script.Transformer) func(i int) {
	if scriptTransformer == nil || scriptTransformer.IsEmpty() {
		return func(int) {}
	}
	return func(i int) {
		scriptTransformer.SetHTTPDoer(s.scriptHTTPClients[i])
	}
}

func (s sarin) workerStatsWithDynamic(
	jobs *jobSource,
	req *fasthttp.Request,
	resp *fasthttp.Response,
	requestGenerator RequestGenerator,
	nextClientIndex clientIndexGenerator,
	bindScriptProxy func(int),
	counter *atomic.Uint64,
	sendLog runtimeLogger,
	sendRespLog respLogger,
) {
	for jobs.next() {
		req.Reset()

		// Bound before generation so scripts' http.* calls use the main request's proxy.
		clientIndex := nextClientIndex()
		bindScriptProxy(clientIndex)
		err := requestGenerator(req)
		if s.jobsCtx.Err() != nil {
			break
		}
		if err != nil {
			s.responses.Add(requestErrorKey(err), 0)
			sendLog(runtimeLogLevelError, err.Error())
			counter.Add(1)
			continue
		}

		startTime := time.Now()
		err = s.hostClients[clientIndex].DoTimeout(req, resp, s.timeout)
		respDuration := time.Since(startTime)

		if err != nil {
			s.responses.Add(responseErrorKey(err), respDuration)
		} else {
			s.responses.Add(statusCodeToString(resp.StatusCode()), respDuration)
			sendRespLog(respDuration, resp)
		}
		counter.Add(1)
	}
}

func (s sarin) workerStatsWithStatic(
	jobs *jobSource,
	req *fasthttp.Request,
	resp *fasthttp.Response,
	requestGenerator RequestGenerator,
	nextClientIndex clientIndexGenerator,
	counter *atomic.Uint64,
	sendLog runtimeLogger,
	sendRespLog respLogger,
) {
	if err := requestGenerator(req); err != nil {
		// Static request generation failed, so record all jobs as errors
		errorKey := requestErrorKey(err)
		for jobs.next() {
			s.responses.Add(errorKey, 0)
			sendLog(runtimeLogLevelError, err.Error())
			counter.Add(1)
		}
		return
	}

	for jobs.next() {
		startTime := time.Now()
		err := s.hostClients[nextClientIndex()].DoTimeout(req, resp, s.timeout)
		respDuration := time.Since(startTime)
		if err != nil {
			s.responses.Add(responseErrorKey(err), respDuration)
		} else {
			s.responses.Add(statusCodeToString(resp.StatusCode()), respDuration)
			sendRespLog(respDuration, resp)
		}
		counter.Add(1)
	}
}

func (s sarin) workerNoStatsWithDynamic(
	jobs *jobSource,
	req *fasthttp.Request,
	resp *fasthttp.Response,
	requestGenerator RequestGenerator,
	nextClientIndex clientIndexGenerator,
	bindScriptProxy func(int),
	counter *atomic.Uint64,
	sendLog runtimeLogger,
	sendRespLog respLogger,
) {
	for jobs.next() {
		req.Reset()
		// Bound before generation so scripts' http.* calls use the main request's proxy.
		clientIndex := nextClientIndex()
		bindScriptProxy(clientIndex)
		err := requestGenerator(req)
		if s.jobsCtx.Err() != nil {
			break
		}
		if err != nil {
			sendLog(runtimeLogLevelError, err.Error())
			counter.Add(1)
			continue
		}
		startTime := time.Now()
		err = s.hostClients[clientIndex].DoTimeout(req, resp, s.timeout)
		if err == nil {
			sendRespLog(time.Since(startTime), resp)
		}
		counter.Add(1)
	}
}

func (s sarin) workerNoStatsWithStatic(
	jobs *jobSource,
	req *fasthttp.Request,
	resp *fasthttp.Response,
	requestGenerator RequestGenerator,
	nextClientIndex clientIndexGenerator,
	counter *atomic.Uint64,
	sendLog runtimeLogger,
	sendRespLog respLogger,
) {
	if err := requestGenerator(req); err != nil {
		// A download our own stop cancelled is not a request error.
		if s.jobsCtx.Err() == nil || !errors.Is(err, context.Canceled) {
			sendLog(runtimeLogLevelError, err.Error())
		}

		// Static request generation failed, so just count the jobs without sending
		for jobs.next() {
			counter.Add(1)
		}
		return
	}

	for jobs.next() {
		startTime := time.Now()
		err := s.hostClients[nextClientIndex()].DoTimeout(req, resp, s.timeout)
		if err == nil {
			sendRespLog(time.Since(startTime), resp)
		}
		counter.Add(1)
	}
}

func (s sarin) workerDryRunStatsWithDynamic(
	jobs *jobSource,
	req *fasthttp.Request,
	requestGenerator RequestGenerator,
	nextClientIndex clientIndexGenerator,
	bindScriptProxy func(int),
	counter *atomic.Uint64,
	sendLog runtimeLogger,
) {
	for jobs.next() {
		req.Reset()
		// Nothing is sent, this only binds a proxy for the scripts' http.* calls.
		bindScriptProxy(nextClientIndex())
		startTime := time.Now()
		err := requestGenerator(req)
		if s.jobsCtx.Err() != nil {
			break
		}
		if err != nil {
			s.responses.Add(requestErrorKey(err), time.Since(startTime))
			sendLog(runtimeLogLevelError, err.Error())
			counter.Add(1)
			continue
		}
		s.responses.Add(dryRunResponseKey, time.Since(startTime))
		counter.Add(1)
	}
}

func (s sarin) workerDryRunStatsWithStatic(
	jobs *jobSource,
	req *fasthttp.Request,
	requestGenerator RequestGenerator,
	counter *atomic.Uint64,
	sendLog runtimeLogger,
) {
	if err := requestGenerator(req); err != nil {
		// Static request generation failed, so record all jobs as errors
		errorKey := requestErrorKey(err)
		for jobs.next() {
			s.responses.Add(errorKey, 0)
			sendLog(runtimeLogLevelError, err.Error())
			counter.Add(1)
		}
		return
	}

	for jobs.next() {
		s.responses.Add(dryRunResponseKey, 0)
		counter.Add(1)
	}
}

func (s sarin) workerDryRunNoStatsWithDynamic(
	jobs *jobSource,
	req *fasthttp.Request,
	requestGenerator RequestGenerator,
	nextClientIndex clientIndexGenerator,
	bindScriptProxy func(int),
	counter *atomic.Uint64,
	sendLog runtimeLogger,
) {
	for jobs.next() {
		req.Reset()
		// Nothing is sent, this only binds a proxy for the scripts' http.* calls.
		bindScriptProxy(nextClientIndex())
		err := requestGenerator(req)
		if s.jobsCtx.Err() != nil {
			break
		}
		if err != nil {
			sendLog(runtimeLogLevelError, err.Error())
		}
		counter.Add(1)
	}
}

func (s sarin) workerDryRunNoStatsWithStatic(
	jobs *jobSource,
	req *fasthttp.Request,
	requestGenerator RequestGenerator,
	counter *atomic.Uint64,
	sendLog runtimeLogger,
) {
	// A download our own stop cancelled is not a request error.
	if err := requestGenerator(req); err != nil && (s.jobsCtx.Err() == nil || !errors.Is(err, context.Canceled)) {
		sendLog(runtimeLogLevelError, err.Error())
	}

	for jobs.next() {
		counter.Add(1)
	}
}
