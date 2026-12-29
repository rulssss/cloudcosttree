---
name: deploy-policy
description: Writes the least-privilege IAM policy a user, role or CI pipeline needs to deploy AWS infrastructure-as-code, and explains its risks. Use when someone asks what permissions a Terraform, OpenTofu, CloudFormation or Pulumi deploy needs, wants to replace AdministratorAccess on a pipeline, or hits AccessDenied while deploying.
license: Apache-2.0
compatibility: Needs the cloudcosttree MCP server.
---

# Write the IAM policy a deploy needs

This is the policy of whoever runs the deploy, not of the application being
deployed. If the user wants the application's own role, say so: this skill
doesn't cover it.

## 1. Generate it

Call `iam_policy` with `path`:

- **A pipeline that will keep deploying:** the directory or template. The policy
  covers creating, changing and deleting everything in it.
- **A one-off deploy:** the plan as JSON (`terraform show -json <planfile>`) as
  `path`. The policy covers only what that plan creates, updates or deletes.

With a directory, `state_path` (the current state file) adds the real
identifiers. Don't pass `plan_path` for a pipeline: the resources that plan
changes get only what that one change needs, so a later update or delete would
be denied, while the ones it leaves alone keep all their actions.

Both can hold secrets: keep any file you create out of the repository and delete
it after. The tool reads the files and never calls AWS.

## 2. Read all of the answer

- **Privilege escalation:** list each finding and what it lets the holder do.
  It is often unavoidable when the deploy creates roles; then the advice is to
  restrict who can assume the deploy role.
- **Resource types with no mapping:** their actions are missing, so the policy is
  incomplete. Name them.
- **Scope:** if `Resource` is `"*"`, say so. The scope notes tell why.
- **Before the first deploy:** a one-time command an administrator has to run
  first (a service-linked role). The policy doesn't grant it: pass it along.

Don't add or remove actions from memory. If the user hits AccessDenied for an
action the policy lacks, say it is an addition of yours and which error it
answers.

## 3. Hand it over

Give the policy exactly as the tool returned it, or save it where the user says.
Say what is outside it: access to the state backend (the S3 bucket, its lock) and
the permissions of the role itself to be assumed by the pipeline.

Never create or attach it in AWS. Suggest trying it on a non-production account
first.

## If the tools fail

- No cloudcosttree tools: the `cloudcosttree` command isn't installed or its
  server isn't connected. Point to
  https://github.com/rulssss/cloudcosttree#install and stop. Don't write
  the policy from memory instead.
- `iam_policy` fails on the path: report its error. Don't fall back to a broad
  policy.
