# Operator guard for FLEET-509

No route is registered. With no owner selection, omit the route entirely.
Never fall back to an unwrapped handler on a configuration error. Authentication
alone grants no journal access. A future owner process must bind its private
account and journal, enforce Stop and strategy ownership, and reconcile prior
receipts before acting.

For future startup code, choose exactly one configuration. Supply an exact
HTTPS Origin without a path or trailing slash. Use TLS and preserve the
original socket address in RemoteAddr.

```go
cfg := auth.Config{
    Mode: auth.BearerEnv, TokenEnv: "GELT_OPERATOR_TOKEN",
    ExpiresAt: ownerDeadline, Origin: ownerOrigin,
    Limit: 10, Window: time.Minute,
}
```

Use a random bearer value with at least 24 ASCII token characters. Load once
at startup and rebuild the guard on rotation. The shared credential represents
one actor named operator. For individual identities use the proxy variant.

```go
cfg := auth.Config{
    Mode: auth.ProxyHeader, Origin: ownerOrigin,
    TrustedProxies: []netip.Prefix{trustedProxyPrefix},
    IdentityHeader: "X-Operator", Actors: ownerApprovedActors,
    Limit: 10, Window: time.Minute,
}
```

Trust only dedicated proxy addresses. The proxy must authenticate the user,
remove every client copy of the identity header and set one approved value.
Forwarded addresses never establish trust. Clients must send a single matching
Origin on POST, including bearer clients.

Once FLEET-509 has independent owner authorization, the intended startup pattern
inside a function returning error is

```go
guard, err := auth.New(cfg)
if err != nil {
    return err
}
audit := auth.Audit{Path: privateAuditPath}
mux.Handle("POST /operator/strategies/{id}/pause", guard.Wrap(http.HandlerFunc(
    func(w http.ResponseWriter, r *http.Request) {
        ctx := r.Context()
        id, ok := owner.LookupStrategyID(r.PathValue("id"))
        if !ok {
            w.WriteHeader(http.StatusNotFound)
            return
        }
        if audit.Append(ctx, "pause", id, "requested", "operator_request") != nil {
            w.WriteHeader(http.StatusServiceUnavailable)
            return
        }
        outcome, reason, status := owner.Pause(ctx, auth.Actor(ctx), id)
        if audit.Append(ctx, "pause", id, outcome, reason) != nil {
            owner.RequireReconciliation(id)
            w.WriteHeader(http.StatusServiceUnavailable)
            return
        }
        w.WriteHeader(status)
    },
)))
```

The owner methods above are future integration points. Use canonical strategy
IDs and fixed outcome and reason codes only. Never pass request text, credentials
or provider errors. Audit creates a 0600 file in an owner-controlled directory,
appends a single JSON line and syncs before returning. Existing records have
no edit or delete API. Protect the directory and existing file separately
against privileged replacement or truncation. A missing final receipt requires
reconciliation before any repeat action.
