# Categories and groups

Organize transactions into categories and collect related categories into groups. Each profile
keeps its own categories and groups.

| Task | Key | Mouse or touch |
| --- | --- | --- |
| Assign a category | `c` | Pencil button, double-click the Category cell, or **Category** in the selection bar |
| Manage categories | `C` | **Edit categories** in the sidebar |
| Manage category groups | `G` | **Edit groups** in the sidebar |

Creating, renaming, moving, merging, and deleting categories or groups are staged edits. Press
`w` to review them before committing. **Uncategorized** is a protected fallback category and
cannot be removed or modified. See
[Manage categories and groups](guide/editing.md#manage-categories-and-groups) for manager keys
and deletion replacement rules.

## Where categories are managed

| Provider | Management |
| --- | --- |
| Amazon, bank CSV, SimpleFIN, local | Managed locally inside Moneyflow |
| Monarch | Managed in Monarch; `C` and `G` show `Manage Monarch categories and groups in Monarch.` |
| YNAB | Managed in YNAB; `C` and `G` show `Manage YNAB categories and groups in YNAB.` You can assign only existing YNAB categories |

On its first import, an Amazon profile can copy committed categories and groups once from
another profile. See [Import purchases](guide/amazon-mode.md#import-purchases).

Go Moneyflow does not import Python YAML category files. See
[Moving from Python to Go](getting-started/transition.md).
