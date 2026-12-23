package sandbox

import (
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/tool"
	"github.com/jinhuang712/gotato/models"
)

// The descriptions the model reads.
const (
	readDescription  = "Reads text by line, up to 2,000 lines or 30 KiB. If the requested range continues, use the next offset and limit shown."
	writeDescription = "Creates a file, or replaces its whole content, creating missing directories; with append, " +
		"adds content at the end of the file instead. To change part of a file, use edit."
	editDescription = "Replaces one exact piece of text in a file: old_text must match the file exactly and be " +
		"found once, or set replace_all to replace every place it is found. For several changes, make several calls."
	bashDescription = "Runs a shell command in the workspace. Timeout is 120 seconds by default, at most 3,600. Use background for long-running commands. " +
		"Output over 16 KiB or 2,000 lines shows the start and end. Search the saved log for details instead of rerunning the command. " +
		"$" + contract.ScratchpadEnv + " is your Scratchpad."
)

// The specs of the tools. Each viewTool puts its own description in viewSpec,
// since it states the limit of its model.
var (
	readSpec  = tool.Spec[contract.ReadArgs](contract.ToolRead, readDescription, models.ToolEffectRead)
	writeSpec = tool.Sequential(tool.Spec[contract.WriteArgs](contract.ToolWrite, writeDescription, models.ToolEffectWriteLocal))
	editSpec  = tool.Sequential(tool.Spec[contract.EditArgs](contract.ToolEdit, editDescription, models.ToolEffectWriteLocal))
	bashSpec  = tool.Sequential(tool.Spec[contract.BashArgs](contract.ToolBash, bashDescription, models.ToolEffectDestructive))
	viewSpec  = tool.Spec[contract.ViewArgs](contract.ToolView, "", models.ToolEffectRead)
)
