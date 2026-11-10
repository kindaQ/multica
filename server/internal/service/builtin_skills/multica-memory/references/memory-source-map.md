# Memory evidence and operations

| Evidence or operation | Authoritative interface |
| --- | --- |
| Current job request and source cutoff | `multica memory sources <project-id> <job-id>` |
| User corrections and final outcome | The returned interaction comments, chat messages, task context and task result |
| Tool inputs and outputs | Source messages; use `--task <related-task-id>` and `--after <sequence>` |
| Existing knowledge and deletion records | `multica memory list <project-id> --include-deleted --offset <offset>` |
| Full entry and current revision | `multica memory get <project-id> <memory-id>` |
| Accepted write | `multica memory save <project-id> --file <json-file> [--id <memory-id>]` |
| Deletion record | `multica memory delete <project-id> <memory-id> --revision <revision>` |
| Successful review receipt | `multica memory finish <project-id> <job-id>` |

Messages may be incomplete or truncated; never describe missing evidence as
verified. Source IDs must identify material actually read. Use project-specific
scope and prerequisites so future tasks can decide whether a lesson applies.
