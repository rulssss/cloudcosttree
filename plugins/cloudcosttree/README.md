# CloudCostTree plugin

A skill for AI assistants that use the `cloudcosttree mcp` server:

| Skill | Ask for it with |
| --- | --- |
| `deploy-policy` | "What IAM permissions does the pipeline need to deploy this?" |

It needs the `cloudcosttree` command on your PATH, newer than v0.2.50:
[install it](https://github.com/rulssss/cloudcosttree#install) first. Then add
the server, if you haven't yet, and the plugin.

Claude Code:

```sh
claude mcp add cloudcosttree -- cloudcosttree mcp
claude plugin marketplace add rulssss/cloudcosttree
claude plugin install cloudcosttree@cloudcosttree
```

Codex:

```sh
codex mcp add cloudcosttree -- cloudcosttree mcp
codex plugin marketplace add rulssss/cloudcosttree
codex plugin add cloudcosttree@cloudcosttree
```

Cursor: add the server to `.cursor/mcp.json`:

```json
{ "mcpServers": { "cloudcosttree": { "command": "cloudcosttree", "args": ["mcp"] } } }
```

Then open **Customize**, choose **From GitHub Repository** and give it
`https://github.com/rulssss/cloudcosttree`.

Costs, budgets and savings need no skill: with the server added, ask "what does
this branch add per month?" or "make this cheaper".

The policy comes from the tool, not from the assistant's memory. The skill never
creates or attaches it in your AWS account.
