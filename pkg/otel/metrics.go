package otel

import (
	"context"
	"runtime"
	"time"

	otelapi "go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const meterName = "github.com/cksidharthan/rss-cacher"

// the instruments come from the global meter provider. They can be created before otel.New sets the provider,
// the global meter hands them over to it when it is set, so the packages can record without being wired up.
//
// The attributes are the labels of the metrics. Every one of them has a small, fixed set of values, except
// server.address (the host of a source) which has one value per site that is followed.
var (
	meter = otelapi.Meter(meterName)

	// http server, named after the opentelemetry semantic conventions
	httpRequestDuration = must(meter.Float64Histogram("http.server.request.duration",
		metric.WithUnit("s"),
		metric.WithDescription("duration of the http server requests"),
		metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30)))
	httpActiveRequests = must(meter.Int64UpDownCounter("http.server.active_requests",
		metric.WithUnit("{request}"),
		metric.WithDescription("http server requests that are being handled")))
	httpRequestSize = must(meter.Int64Histogram("http.server.request.body.size",
		metric.WithUnit("By"),
		metric.WithDescription("size of the http server request bodies"),
		metric.WithExplicitBucketBoundaries(0, 256, 1024, 4096, 16384, 65536, 262144, 1048576, 8388608, 67108864)))
	httpResponseSize = must(meter.Int64Histogram("http.server.response.body.size",
		metric.WithUnit("By"),
		metric.WithDescription("size of the http server response bodies"),
		metric.WithExplicitBucketBoundaries(0, 256, 1024, 4096, 16384, 65536, 262144, 1048576, 8388608, 67108864)))
	httpPanics = must(meter.Int64Counter("rsscacher.http.panics",
		metric.WithUnit("{panic}"),
		metric.WithDescription("panics recovered while handling a request")))
	httpUnauthorized = must(meter.Int64Counter("rsscacher.http.unauthorized",
		metric.WithUnit("{request}"),
		metric.WithDescription("requests that were turned away for lack of a valid session")))

	// authentication
	authLogins = must(meter.Int64Counter("rsscacher.auth.logins",
		metric.WithUnit("{login}"),
		metric.WithDescription("login attempts by result")))
	authRegistrations = must(meter.Int64Counter("rsscacher.auth.registrations",
		metric.WithUnit("{registration}"),
		metric.WithDescription("registration attempts by result")))
	authLogouts = must(meter.Int64Counter("rsscacher.auth.logouts",
		metric.WithUnit("{logout}"),
		metric.WithDescription("logouts")))

	// polling of the sources
	pollJobs = must(meter.Int64Counter("rsscacher.poll.jobs",
		metric.WithUnit("{job}"),
		metric.WithDescription("finished polls of a source by category and result")))
	pollDuration = must(meter.Float64Histogram("rsscacher.poll.duration",
		metric.WithUnit("s"),
		metric.WithDescription("duration of a poll of a source, by category and result"),
		metric.WithExplicitBucketBoundaries(0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 20, 30)))
	pollInFlight = must(meter.Int64UpDownCounter("rsscacher.poll.in_flight",
		metric.WithUnit("{job}"),
		metric.WithDescription("polls that are running")))
	pollItemsAdded = must(meter.Int64Counter("rsscacher.poll.items.added",
		metric.WithUnit("{item}"),
		metric.WithDescription("items that were new, by category")))
	pollItemsSeen = must(meter.Int64Histogram("rsscacher.poll.items.fetched",
		metric.WithUnit("{item}"),
		metric.WithDescription("items a poll fetched, by category"),
		metric.WithExplicitBucketBoundaries(0, 1, 5, 10, 25, 50, 100, 250)))
	pollBytes = must(meter.Int64Histogram("rsscacher.poll.fetch.size",
		metric.WithUnit("By"),
		metric.WithDescription("size of what a poll downloaded, by category"),
		metric.WithExplicitBucketBoundaries(0, 1024, 16384, 262144, 1048576, 8388608)))

	// serving of the feeds
	feedRequests = must(meter.Int64Counter("rsscacher.feed.requests",
		metric.WithUnit("{request}"),
		metric.WithDescription("requests of a feed by category and result: served, not_modified, unauthorized, not_found")))
)

// must keeps the declarations short. An instrument only fails to be created for an invalid name, which is a
// programming error that the tests find, so the error is handed to the otel error handler and a no-op is used.
func must[T any](instrument T, err error) T {
	if err != nil {
		otelapi.Handle(err)
	}

	return instrument
}

// Result values of the metrics.
const (
	ResultSuccess = "success"
	ResultError   = "error"
)

// HTTPRequestStarted counts a request as active. The returned function must be called when the request is done.
func HTTPRequestStarted(ctx context.Context, method string) func() {
	attrs := metric.WithAttributes(attribute.String("http.request.method", method))
	httpActiveRequests.Add(ctx, 1, attrs)

	return func() { httpActiveRequests.Add(ctx, -1, attrs) }
}

// HTTPRequest is a handled http request. Route is the route pattern, not the path, as the path has too many values
// for a metric. Device is the class of the client, see middlewares.DeviceClass.
type HTTPRequest struct {
	Method        string
	Route         string
	Status        int
	RequestBytes  int64
	ResponseBytes int64
	Duration      time.Duration
	HTMX          bool
	Device        string
}

// RecordHTTPRequest records a handled http request.
func RecordHTTPRequest(ctx context.Context, r HTTPRequest) {
	attrs := metric.WithAttributes(
		attribute.String("http.request.method", r.Method),
		attribute.String("http.route", r.Route),
		attribute.Int("http.response.status_code", r.Status),
		attribute.Bool("rsscacher.htmx", r.HTMX),
		attribute.String("rsscacher.device", r.Device),
	)
	httpRequestDuration.Record(ctx, r.Duration.Seconds(), attrs)

	// the sizes are by route, a size by device or status says little
	sizeAttrs := metric.WithAttributes(attribute.String("http.request.method", r.Method), attribute.String("http.route", r.Route))
	httpRequestSize.Record(ctx, r.RequestBytes, sizeAttrs)
	httpResponseSize.Record(ctx, r.ResponseBytes, sizeAttrs)
}

// RecordHTTPPanic counts a panic that was recovered while handling a request.
func RecordHTTPPanic(ctx context.Context, route string) {
	httpPanics.Add(ctx, 1, metric.WithAttributes(attribute.String("http.route", route)))
}

// RecordUnauthorized counts a request of the api that had no valid session.
func RecordUnauthorized(ctx context.Context, route string, htmx bool) {
	httpUnauthorized.Add(ctx, 1, metric.WithAttributes(attribute.String("http.route", route), attribute.Bool("rsscacher.htmx", htmx)))
}

// RecordLogin counts a login attempt. The result is success, invalid_credentials, invalid_request or error.
func RecordLogin(ctx context.Context, result string) {
	authLogins.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

// RecordRegistration counts a registration attempt. The result is success, or the reason it failed.
func RecordRegistration(ctx context.Context, result string) {
	authRegistrations.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

// RecordLogout counts a logout.
func RecordLogout(ctx context.Context) {
	authLogouts.Add(ctx, 1)
}

// PollStarted counts a poll as in flight. The returned function must be called when it is done.
func PollStarted(ctx context.Context) func() {
	pollInFlight.Add(ctx, 1)

	return func() { pollInFlight.Add(ctx, -1) }
}

// Poll is a finished poll of a source. Result is success, not_modified, fetch_error, store_error or cancelled. Host
// is the site of the source, empty when it is not known.
type Poll struct {
	Category   string
	Result     string
	Host       string
	Duration   time.Duration
	Fetched    int
	NewItems   int
	BytesRead  int64
	Throttled  bool
	NextInSecs float64
}

// RecordPoll records a finished poll of a source.
func RecordPoll(ctx context.Context, p Poll) {
	pollJobs.Add(ctx, 1, metric.WithAttributes(
		attribute.String("category", p.Category),
		attribute.String("result", p.Result),
		attribute.String("server.address", p.Host)))
	pollDuration.Record(ctx, p.Duration.Seconds(), metric.WithAttributes(
		attribute.String("category", p.Category), attribute.String("result", p.Result)))

	category := metric.WithAttributes(attribute.String("category", p.Category))

	if p.Result == ResultSuccess {
		pollItemsSeen.Record(ctx, int64(p.Fetched), category)
		pollBytes.Record(ctx, p.BytesRead, category)
	}

	if p.NewItems > 0 {
		pollItemsAdded.Add(ctx, int64(p.NewItems), category)
	}
}

// RecordFeedRequest counts a request of a feed. The result is served, not_modified, unauthorized or not_found.
func RecordFeedRequest(ctx context.Context, category, result string) {
	feedRequests.Add(ctx, 1, metric.WithAttributes(attribute.String("category", category), attribute.String("result", result)))
}

// RegisterRuntimeGauges registers the gauges of the go runtime and the process: goroutines, memory and the garbage
// collector. started is when the application started.
func RegisterRuntimeGauges(started time.Time) error {
	int64Gauge := func(name, unit, description string) (metric.Int64Observable, error) {
		return meter.Int64ObservableGauge(name, metric.WithUnit(unit), metric.WithDescription(description))
	}

	var (
		err         error
		goroutines  metric.Int64Observable
		gomaxprocs  metric.Int64Observable
		heapAlloc   metric.Int64Observable
		heapInuse   metric.Int64Observable
		heapIdle    metric.Int64Observable
		heapSys     metric.Int64Observable
		heapObjects metric.Int64Observable
		stackInuse  metric.Int64Observable
		sysTotal    metric.Int64Observable
		nextGC      metric.Int64Observable
	)

	for _, g := range []struct {
		target      *metric.Int64Observable
		name, unit  string
		description string
	}{
		{&goroutines, "process.runtime.go.goroutines", "{goroutine}", "goroutines that currently exist"},
		{&gomaxprocs, "process.runtime.go.gomaxprocs", "{thread}", "threads that can run go code at the same time"},
		{&heapAlloc, "process.runtime.go.mem.heap_alloc", "By", "bytes of allocated heap objects"},
		{&heapInuse, "process.runtime.go.mem.heap_inuse", "By", "bytes in in-use heap spans"},
		{&heapIdle, "process.runtime.go.mem.heap_idle", "By", "bytes in idle heap spans"},
		{&heapSys, "process.runtime.go.mem.heap_sys", "By", "bytes of heap memory obtained from the os"},
		{&heapObjects, "process.runtime.go.mem.heap_objects", "{object}", "allocated heap objects"},
		{&stackInuse, "process.runtime.go.mem.stack_inuse", "By", "bytes in stack spans"},
		{&sysTotal, "process.runtime.go.mem.sys", "By", "bytes of memory obtained from the os in total"},
		{&nextGC, "process.runtime.go.gc.next", "By", "heap size at which the next garbage collection starts"},
	} {
		if *g.target, err = int64Gauge(g.name, g.unit, g.description); err != nil {
			return err
		}
	}

	gcCount, err := meter.Int64ObservableCounter("process.runtime.go.gc.count",
		metric.WithUnit("{cycle}"), metric.WithDescription("completed garbage collection cycles"))
	if err != nil {
		return err
	}

	mallocs, err := meter.Int64ObservableCounter("process.runtime.go.mem.mallocs",
		metric.WithUnit("{object}"), metric.WithDescription("heap objects allocated, cumulative"))
	if err != nil {
		return err
	}

	frees, err := meter.Int64ObservableCounter("process.runtime.go.mem.frees",
		metric.WithUnit("{object}"), metric.WithDescription("heap objects freed, cumulative"))
	if err != nil {
		return err
	}

	allocated, err := meter.Int64ObservableCounter("process.runtime.go.mem.allocated",
		metric.WithUnit("By"), metric.WithDescription("bytes allocated for heap objects, cumulative"))
	if err != nil {
		return err
	}

	gcPause, err := meter.Float64ObservableCounter("process.runtime.go.gc.pause_total",
		metric.WithUnit("s"), metric.WithDescription("cumulative time the program was paused by the garbage collector"))
	if err != nil {
		return err
	}

	uptime, err := meter.Float64ObservableGauge("process.uptime",
		metric.WithUnit("s"), metric.WithDescription("seconds since the application started"))
	if err != nil {
		return err
	}

	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)

		o.ObserveInt64(goroutines, int64(runtime.NumGoroutine()))
		o.ObserveInt64(gomaxprocs, int64(runtime.GOMAXPROCS(0)))
		o.ObserveInt64(heapAlloc, int64(mem.HeapAlloc))
		o.ObserveInt64(heapInuse, int64(mem.HeapInuse))
		o.ObserveInt64(heapIdle, int64(mem.HeapIdle))
		o.ObserveInt64(heapSys, int64(mem.HeapSys))
		o.ObserveInt64(heapObjects, int64(mem.HeapObjects))
		o.ObserveInt64(stackInuse, int64(mem.StackInuse))
		o.ObserveInt64(sysTotal, int64(mem.Sys))
		o.ObserveInt64(nextGC, int64(mem.NextGC))
		o.ObserveInt64(gcCount, int64(mem.NumGC))
		o.ObserveInt64(mallocs, int64(mem.Mallocs))
		o.ObserveInt64(frees, int64(mem.Frees))
		o.ObserveInt64(allocated, int64(mem.TotalAlloc))
		o.ObserveFloat64(gcPause, time.Duration(mem.PauseTotalNs).Seconds())
		o.ObserveFloat64(uptime, time.Since(started).Seconds())

		return nil
	},
		goroutines, gomaxprocs, heapAlloc, heapInuse, heapIdle, heapSys, heapObjects, stackInuse, sysTotal, nextGC,
		gcCount, mallocs, frees, allocated, gcPause, uptime)

	return err
}

// RegisterBuildInfo registers the gauge that tells which build runs: its value is always 1, the version is in its
// attributes, so it can be graphed next to the other metrics and shows a deploy.
func RegisterBuildInfo(version, revision, goVersion string) error {
	info, err := meter.Int64ObservableGauge("rsscacher.build.info",
		metric.WithUnit("{build}"), metric.WithDescription("the build that runs, always 1, see the attributes"))
	if err != nil {
		return err
	}

	attrs := metric.WithAttributes(
		attribute.String("version", version),
		attribute.String("revision", revision),
		attribute.String("go_version", goVersion),
	)

	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		o.ObserveInt64(info, 1, attrs)

		return nil
	}, info)

	return err
}

// SourceStates are the numbers of sources by state, as stored. Total counts every source, the others are the ones
// in that state.
type SourceStates struct {
	Total   int64
	Paused  int64
	Failing int64
	Public  int64
}

// RegisterSourceGauges registers the gauges of the state of the sources. states is read on every metrics export.
func RegisterSourceGauges(states func() (SourceStates, error)) error {
	gauge := func(name, description string) (metric.Int64Observable, error) {
		return meter.Int64ObservableGauge(name, metric.WithUnit("{source}"), metric.WithDescription(description))
	}

	total, err := gauge("rsscacher.sources.total", "sources that are followed")
	if err != nil {
		return err
	}

	paused, err := gauge("rsscacher.sources.paused", "sources that are paused")
	if err != nil {
		return err
	}

	failing, err := gauge("rsscacher.sources.failing", "sources whose last poll failed")
	if err != nil {
		return err
	}

	public, err := gauge("rsscacher.sources.public", "sources whose feed can be read without the token")
	if err != nil {
		return err
	}

	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s, err := states()
		if err != nil {
			return err
		}

		o.ObserveInt64(total, s.Total)
		o.ObserveInt64(paused, s.Paused)
		o.ObserveInt64(failing, s.Failing)
		o.ObserveInt64(public, s.Public)

		return nil
	}, total, paused, failing, public)

	return err
}

// InitCounters creates the series of the counters whose labels have a fixed set of values, at zero. A counter only
// exists once something is counted, so without this the failures that did not happen yet are missing, and a ratio
// or an alert that uses them has nothing to calculate with. Call it once at startup.
func InitCounters(ctx context.Context) {
	for _, result := range []string{ResultSuccess, "invalid_credentials", "invalid_request", ResultError} {
		authLogins.Add(ctx, 0, metric.WithAttributes(attribute.String("result", result)))
	}

	for _, result := range []string{ResultSuccess, "closed", "email_taken", "weak_password", "invalid_email", "invalid_request", ResultError} {
		authRegistrations.Add(ctx, 0, metric.WithAttributes(attribute.String("result", result)))
	}

	authLogouts.Add(ctx, 0)
	httpPanics.Add(ctx, 0, metric.WithAttributes(attribute.String("http.route", unmatchedRoute)))

	for _, category := range []string{"youtube", "rss", "reddit"} {
		for _, result := range []string{ResultSuccess, "not_modified", "fetch_error", "store_error"} {
			pollJobs.Add(ctx, 0, metric.WithAttributes(attribute.String("category", category), attribute.String("result", result), attribute.String("server.address", "")))
		}

		for _, result := range []string{"served", "not_modified", "unauthorized", "not_found"} {
			feedRequests.Add(ctx, 0, metric.WithAttributes(attribute.String("category", category), attribute.String("result", result)))
		}
	}
}

// unmatchedRoute is the route label of the requests that no route handles, see middlewares.Metrics.
const unmatchedRoute = "unmatched"
