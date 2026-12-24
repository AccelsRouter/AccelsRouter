package common

// UsageBodyDebugKey carries the authenticated API key's explicit opt-in for
// request/response body structure recording. It is never read from client
// headers or JSON request fields, so a caller cannot enable it for itself.
const UsageBodyDebugKey = "custom_usage_body_debug"
