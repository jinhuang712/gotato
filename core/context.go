package core

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/internal/hostlink"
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
	for _, key := range slices.Sorted(maps.Keys(block.Attrs)) {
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

var _ ContextBuilder = ContextBuilderFunc(nil)

// Build implements ContextBuilder.
func (f ContextBuilderFunc) Build(ctx context.Context, snapshot ContextSnapshot) (ModelContext, error) {
	return f(ctx, snapshot)
}

// The keys of ModelContext.Metadata that every ContextBuilder sets. The Record's
// inspection reads the first one too.
const (
	metadataStrategy = hostlink.MetadataStrategy
	metadataSource   = "source_messages"
	metadataSelected = "selected_messages"
	metadataDropped  = "dropped_messages"
)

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
				metadataStrategy: "full_history",
				metadataSource:   count,
				metadataSelected: count,
				metadataDropped:  "0",
			},
		}, nil
	})
}
