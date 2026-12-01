package rules

import "context"

type targetFstabKey struct{}

func WithTargetFstab(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, targetFstabKey{}, path)
}

func TargetFstabFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if p, ok := ctx.Value(targetFstabKey{}).(string); ok {
		return p
	}
	return ""
}

// TargetFstabSpecified distinguishes an anonymous stream from legacy rule callers
// that intentionally use their default target.
func TargetFstabSpecified(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	_, ok := ctx.Value(targetFstabKey{}).(string)
	return ok
}

type liveMountChecksKey struct{}

// WithLiveMountChecks opts into optional live mountinfo and ESP permission checks.
func WithLiveMountChecks(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, liveMountChecksKey{}, true)
}

// LiveMountChecksEnabled reports whether optional live mount checks are enabled.
func LiveMountChecksEnabled(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	enabled, _ := ctx.Value(liveMountChecksKey{}).(bool)
	return enabled
}
