package gotato

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// renderBlocks renders Blocks one per line, attributes in sorted order so
// the output is byte-stable for identical input.
func renderBlocks(blocks []ContextBlock) string {
	var b strings.Builder
	for i, block := range blocks {
		if i > 0 {
			b.WriteByte('\n')
		}
		if block.Tag == "" {
			b.WriteString(block.Text)
			continue
		}
		writeTaggedBlock(&b, block)
	}
	return b.String()
}

// writeTaggedBlock writes block as <tag attr="value">text</tag>, attributes
// in sorted order.
func writeTaggedBlock(b *strings.Builder, block ContextBlock) {
	b.WriteByte('<')
	b.WriteString(block.Tag)
	keys := make([]string, 0, len(block.Attrs))
	for key := range block.Attrs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		b.WriteByte(' ')
		b.WriteString(key)
		b.WriteString(`="`)
		b.WriteString(strings.ReplaceAll(block.Attrs[key], `"`, `&quot;`))
		b.WriteByte('"')
	}
	b.WriteByte('>')
	if strings.Contains(block.Text, "\n") {
		b.WriteByte('\n')
		b.WriteString(block.Text)
		b.WriteByte('\n')
	} else {
		b.WriteString(block.Text)
	}
	b.WriteString("</")
	b.WriteString(block.Tag)
	b.WriteByte('>')
}

// renderSystem returns the system prompt: the instructions followed by the
// static Blocks.
func (c ModelContext) renderSystem() string {
	if len(c.System) == 0 {
		return c.SystemInstructions
	}
	rendered := renderBlocks(c.System)
	if c.SystemInstructions == "" {
		return rendered
	}
	return c.SystemInstructions + "\n\n" + rendered
}

// ContextBuilderFunc adapts a function to ContextBuilder.
type ContextBuilderFunc func(context.Context, ContextSnapshot) (ModelContext, error)

// Build implements ContextBuilder.
func (f ContextBuilderFunc) Build(ctx context.Context, snapshot ContextSnapshot) (ModelContext, error) {
	return f(ctx, snapshot)
}

// FullHistoryContext is the default ContextBuilder: the Model sees the whole
// committed Transcript, append-only. History shrinks only through an
// explicit compaction of the Session, never by selection here, so the request
// prefix stays byte-stable across Turns and provider prompt caches hit.
func FullHistoryContext() ContextBuilder {
	return ContextBuilderFunc(func(_ context.Context, snapshot ContextSnapshot) (ModelContext, error) {
		count := strconv.Itoa(len(snapshot.Messages))
		return ModelContext{
			SystemInstructions: snapshot.SystemInstructions,
			Messages:           snapshot.Messages,
			Metadata: map[string]string{
				"strategy":          "full_history",
				"source_messages":   count,
				"selected_messages": count,
				"dropped_messages":  "0",
			},
		}, nil
	})
}

// ContextBuilderFunc implements this Extension, which the compiler checks here.
var _ ContextBuilder = ContextBuilderFunc(nil)
