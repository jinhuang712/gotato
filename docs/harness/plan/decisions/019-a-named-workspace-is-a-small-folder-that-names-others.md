# 019. A named Workspace is a small folder that names others

Decided: 2026-12-09

---

## The problem

A person's work is often in several folders, and its rules and skills belong to the work. A Session works in one folder, which its tools, its rules, its skills and its place in the list all read. A named Workspace binds several folders, and a conversation of it is started in none of them.

---

## The choice

- **It is a folder itself.** `~/.config/gotato/workspaces/<id>` holds `workspace.json` (its name and folders), `AGENTS.md` and `.gotato/skills`, and its conversations work in it as in any folder. Its rules, its skills and the change of either are then those of any folder, and only the bound folders are new.
- **The instruction names the folders**, and tells the model to name files by absolute paths, since a command starts in the Workspace's own folder. It says too that no file of the work belongs there.
- **From the wide to the narrow.** Rules add up: Global, the Workspace, then each bound folder in the person's order. Of two skills of one name the bound folder's is used, then the Workspace's, then the Global one.
- **The Agent changes the settings with the tools it has**, when the person asks. A change counts at the next message, as every change of the configuration does.
- **Removing one deletes nothing.** `workspace.json` is renamed, and the conversations go on in what is then a plain folder.

---

## Not chosen

- **A Session that holds a list of folders.** Every part that reads a Session's one folder would change, and a folder bound later would not reach the conversations that exist.
- **The first bound folder as the place where commands start.** The person said that a conversation is started in none of them, and reordering or unbinding a folder would move the conversations.
- **A tool for the settings.** They are plain files, which `write` and `edit` change.

---

## Consequences

"Only when the person asks" is an instruction to the model and no lock. A relative path means the settings folder, so a model that forgets the absolute path writes there. Only a folder directly under `workspaces` counts, so a `workspace.json` in a cloned repository binds nothing.
