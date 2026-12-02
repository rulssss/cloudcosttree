package tree

import "bytes"

// captureRender runs fn against a fresh bytes.Buffer and returns the
// rendered output as a string. Shared by every Render*/RenderLegend smoke
// test in this package — none of them care about io.Writer semantics
// themselves, only about what ends up in the buffer.
func captureRender(fn func(w *bytes.Buffer)) string {
	var buf bytes.Buffer
	fn(&buf)
	return buf.String()
}
