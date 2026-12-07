package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/attribute"

	"github.com/3th1nk/mammoth/internal/bmcweb"
	"github.com/3th1nk/mammoth/internal/obs"
)

// RequestID seeds the request-scoped logger and the X-Request-Id response
// header (docs/03-api.md §4). Everything downstream logs with it.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader("X-Request-Id")
		if id == "" {
			var b [8]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		c.Header("X-Request-Id", id)
		ctx := obs.IntoContext(c.Request.Context(), obs.FromContext(c.Request.Context()).With(obs.FieldRequestID, id))
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

// BearerAuth enforces the static API token (first-version auth per
// docs/02-architecture.md §5.4; an external IdP adapter point is reserved).
// Liveness/readiness stay public so orchestrators can probe unauthenticated.
func BearerAuth(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		switch {
		case c.FullPath() == "/healthz", c.FullPath() == "/readyz":
			c.Next()
			return
		case strings.HasPrefix(c.FullPath(), "/render/"),
			strings.HasPrefix(c.FullPath(), "/netboot/"),
			c.FullPath() == "/bmcweb/:id/session",
			c.FullPath() == "/api/v1/images/:id/file":
			// Machine-facing surface: the task token in the path is the
			// credential (docs/06-install-pipeline.md §2.1, §3.3). The dd
			// image file route (docs/04-install-spec.md §5.45) joins the same trust
			// model — the provisioning L2 is the boundary, and the image id
			// in the spec snapshot is what names the bytes. The bmcweb
			// session route validates its own token (?token= or bearer)
			// before anything is served (internal/bmcweb).
			c.Next()
			return
		case c.FullPath() == "" && cookiePresent(c, bmcweb.GateCookie):
			// NoRoute territory claimed by the bmcweb console proxy: the
			// vendor web app's absolute paths (/redfish, /src, ...) carry
			// the gate cookie instead of the bearer header. Signature and
			// machine binding are verified inside TryProxy before anything
			// is served — presence here is routing, not authorization.
			c.Next()
			return
		}
		if token == "" {
			problem(c, http.StatusServiceUnavailable, "SCHEMA_AUTH_UNCONFIGURED",
				"Auth not configured", "no API token configured on the server", false)
			c.Abort()
			return
		}
		const prefix = "Bearer "
		hdr := c.GetHeader("Authorization")
		if len(hdr) <= len(prefix) || hdr[:len(prefix)] != prefix || hdr[len(prefix):] != token {
			problem(c, http.StatusUnauthorized, "SCHEMA_UNAUTHORIZED", "Unauthorized",
				"missing or invalid bearer token", false)
			c.Abort()
			return
		}
		c.Next()
	}
}

// cookiePresent reports whether the named cookie rode the request (presence
// only — value verification belongs to the consumer).
func cookiePresent(c *gin.Context, name string) bool {
	_, err := c.Cookie(name)
	return err == nil
}

// OTelSpan opens a boundary span per HTTP request with standard attributes.
func OTelSpan() gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, span := obs.Tracer().Start(c.Request.Context(), "http."+c.Request.Method+" "+c.FullPath())
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		span.SetAttributes(
			attribute.Int("http.status_code", c.Writer.Status()),
			attribute.String("http.route", c.FullPath()),
		)
		span.End()
	}
}

// MetricsMiddleware records request duration by route template.
func MetricsMiddleware(m *obs.Metrics) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		if m == nil {
			return
		}
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		m.HTTPDur.WithLabelValues(c.Request.Method, route, strconv.Itoa(c.Writer.Status())).
			Observe(time.Since(start).Seconds())
	}
}

// clientIPKey carries the peer address of the HTTP request (RemoteIP, NOT
// the X-Forwarded-For-aware ClientIP: the machine face is talked to directly
// over the provisioning L2 and the completion report's source address is
// the one fact that survives any addressing scheme).
type clientIPKey struct{}

// ClientIP records the request peer address into the request context.
func ClientIP() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request = c.Request.WithContext(
			context.WithValue(c.Request.Context(), clientIPKey{}, c.RemoteIP()))
		c.Next()
	}
}

// ClientIPFromContext returns the recorded peer address ("" when absent).
func ClientIPFromContext(ctx context.Context) string {
	s, _ := ctx.Value(clientIPKey{}).(string)
	return s
}
