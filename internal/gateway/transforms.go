// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"encoding/json"
	"fmt"
)

// CacheTransform rewrites a fetched model cache before it is written. It is
// the escape hatch for the one thing a spec cannot express: knowledge about a
// specific client's quirks. It returns the serialized document and whether it
// changed anything.
type CacheTransform func(ctx *Context, parsed map[string]any) (string, bool)

// cacheTransforms maps the names a spec may reference to their implementations.
// A spec naming an unregistered transform fails validation rather than
// silently writing an untransformed cache.
var cacheTransforms = map[string]CacheTransform{
	"claude_1m_suffix": claude1MSuffixTransform,
}

func lookupCacheTransform(name string) CacheTransform {
	return cacheTransforms[name]
}

// claude1MSuffixTransform tags every non-exempt >=1M-context model so Claude
// Code's picker sizes it against the 1M window. See claude.go for which ids are
// exempt and why.
func claude1MSuffixTransform(ctx *Context, parsed map[string]any) (string, bool) {
	patched := applyClaude1MSuffix(parsed)
	if patched == 0 {
		return "", false
	}
	reserialized, err := json.Marshal(parsed)
	if err != nil {
		return "", false
	}
	_, _ = fmt.Fprintf(ctx.Stdout, "  applied [1m] context suffix to %d model(s)\n", patched)
	return string(reserialized), true
}
