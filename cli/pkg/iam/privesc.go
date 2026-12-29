package iam

import (
	"sort"

	"github.com/rulssss/cloudcosttree/cli/pkg/i18n"
)

// This file flags known AWS privilege-escalation techniques that the
// generated policy's *action set* enables, independent of the Resource
// scoping caveat in policy.go. The generator's job is to grant exactly the
// actions a deployment needs; some of those actions (iam:PassRole to a
// compute service, direct iam: principal/policy mutation) are also the
// building blocks of documented escalation paths, and with the generator's
// blanket "Resource": "*" a holder of the policy can aim them at any
// principal or role in the account. This is expected for a deployer that
// manages IAM or hands roles to compute — the point of surfacing it is so
// whoever attaches the policy does it knowingly (restrict who can assume
// the deployer identity, narrow Resource) rather than by omission.
//
// Provenance of the technique list — every entry traces to a public,
// checkable catalog, and every action string below also appears in an
// ActionSet in mappings.go (so the combination is actually reachable and
// the action name is one this package already vets, not a paraphrase):
//
//   - rhinoRef: Rhino Security Labs, "AWS IAM Privilege Escalation –
//     Methods and Mitigation"
//     (https://rhinosecuritylabs.com/aws/aws-privilege-escalation-methods-mitigation-part-1/),
//     method names as used by their aws_escalate.py.
//   - pmapperRef: NCC Group PMapper's local privilege-escalation checks
//     (https://github.com/nccgroup/PMapper), which extend the Rhino set to
//     SageMaker and CodeBuild.
//   - hackingTheCloudRef: Hacking the Cloud's page on rewriting an EC2
//     instance's user data.
const (
	rhinoRef           = `Rhino Security Labs, "AWS IAM Privilege Escalation – Methods and Mitigation" (rhinosecuritylabs.com/aws/aws-privilege-escalation-methods-mitigation-part-1)`
	hackingTheCloudRef = `Hacking the Cloud, "EC2 Privilege Escalation Through User Data" (hackingthe.cloud/aws/exploitation/local_ec2_priv_esc_through_user_data)`
	pmapperRef         = `NCC Group PMapper local privilege-escalation checks (github.com/nccgroup/PMapper)`
)

// PrivescSeverity ranks how directly a finding yields escalation.
type PrivescSeverity string

const (
	// PrivescHigh: the action set lets the holder run code as, or take the
	// identity of, an arbitrary role/principal (PassRole to compute, or
	// overwriting code that already runs as a role).
	PrivescHigh PrivescSeverity = "high"
	// PrivescNotable: a single IAM action that, on "Resource": "*", is a
	// documented escalation vector (attach/put a policy, mint a
	// credential, join a group).
	PrivescNotable PrivescSeverity = "notable"
)

// PrivescFinding is one matched technique.
type PrivescFinding struct {
	// Method is the catalog name of the technique (e.g. the aws_escalate.py
	// key), so a reader can look it up verbatim.
	Method string `json:"Method"`
	// Severity is PrivescHigh or PrivescNotable.
	Severity PrivescSeverity `json:"Severity"`
	// Summary is one sentence on what the holder could do.
	Summary string `json:"Summary"`
	// Actions is the subset of the generated policy's actions that make up
	// this technique, sorted.
	Actions []string `json:"Actions"`
	// Resources is the set of input resource types whose mapping
	// contributed one of Actions, sorted — so the finding names what in the
	// stack pulled the dangerous action in.
	Resources []string `json:"Resources"`
	// Reference cites the public catalog the technique comes from.
	Reference string `json:"Reference"`
}

type privescTechnique struct {
	method    string
	severity  PrivescSeverity
	summary   string
	required  []string // ALL must be present in the policy's action union
	reference string
}

// privescTechniques is the curated list. Each required action is verified
// against mappings.go by TestPrivescActionsAreReachable.
var privescTechniques = []privescTechnique{
	// ── PassRole → compute (run code as an arbitrary role) ───────────────
	{
		method:    "PassExistingRoleToNewLambdaThenInvoke",
		severity:  PrivescHigh,
		summary:   i18n.Mark(`iam:PassRole + lambda:CreateFunction: create a Lambda function that runs as any role that can be passed (any role in the account under "Resource": "*") — invoking it (lambda:InvokeFunction, or an event source) then runs code with that role's permissions.`),
		required:  []string{"iam:PassRole", "lambda:CreateFunction"},
		reference: rhinoRef,
	},
	{
		method:    "CreateEC2WithExistingIP",
		severity:  PrivescHigh,
		summary:   i18n.Mark(`iam:PassRole + ec2:RunInstances: launch an EC2 instance with an arbitrary instance-profile role and retrieve that role's credentials from the instance metadata service.`),
		required:  []string{"iam:PassRole", "ec2:RunInstances"},
		reference: rhinoRef,
	},
	{
		method:    "EC2PrivilegeEscalationThroughUserData",
		severity:  PrivescHigh,
		summary:   i18n.Mark(`ec2:ModifyInstanceAttribute + ec2:StopInstances + ec2:StartInstances: stop an instance, replace its user data and start it again, running code on it with the role it already has.`),
		required:  []string{"ec2:ModifyInstanceAttribute", "ec2:StopInstances", "ec2:StartInstances"},
		reference: hackingTheCloudRef,
	},
	{
		// PMapper has no method names: this one follows Rhino's style.
		method:    "PassExistingRoleToRunningEC2",
		severity:  PrivescHigh,
		summary:   i18n.Mark(`iam:PassRole + ec2:AssociateIamInstanceProfile: attach an arbitrary instance-profile role to an instance and retrieve that role's credentials from its metadata service.`),
		required:  []string{"iam:PassRole", "ec2:AssociateIamInstanceProfile"},
		reference: pmapperRef,
	},
	{
		method:    "PassExistingRoleToNewGlueDevEndpoint",
		severity:  PrivescHigh,
		summary:   i18n.Mark(`iam:PassRole + glue:CreateDevEndpoint: create a Glue development endpoint with an arbitrary role and use its shell to obtain that role's credentials.`),
		required:  []string{"iam:PassRole", "glue:CreateDevEndpoint"},
		reference: rhinoRef,
	},
	{
		method:    "PassExistingRoleToCloudFormation",
		severity:  PrivescHigh,
		summary:   i18n.Mark(`iam:PassRole + cloudformation:CreateStack: create a CloudFormation stack that runs with an arbitrary role, letting the template make any API call that role permits.`),
		required:  []string{"iam:PassRole", "cloudformation:CreateStack"},
		reference: rhinoRef,
	},
	{
		method:    "PassExistingRoleToNewSageMakerNotebook",
		severity:  PrivescHigh,
		summary:   i18n.Mark(`iam:PassRole + sagemaker:CreateNotebookInstance: attach an arbitrary role to a notebook instance, then (with a presigned URL) run code inside it as that role.`),
		required:  []string{"iam:PassRole", "sagemaker:CreateNotebookInstance"},
		reference: pmapperRef,
	},
	{
		method:    "PassExistingRoleToNewSageMakerTrainingJob",
		severity:  PrivescHigh,
		summary:   i18n.Mark(`iam:PassRole + sagemaker:CreateTrainingJob: run a training job with an arbitrary role and exfiltrate that role's credentials from the training container.`),
		required:  []string{"iam:PassRole", "sagemaker:CreateTrainingJob"},
		reference: pmapperRef,
	},
	{
		method:    "PassExistingRoleToNewCodeBuildProject",
		severity:  PrivescHigh,
		summary:   i18n.Mark(`iam:PassRole + codebuild:CreateProject: create a CodeBuild project that runs as an arbitrary role — starting a build (codebuild:StartBuild) then executes attacker buildspec commands with that role's credentials.`),
		required:  []string{"iam:PassRole", "codebuild:CreateProject"},
		reference: pmapperRef,
	},
	{
		method:    "EditExistingLambdaFunctionWithRole",
		severity:  PrivescHigh,
		summary:   i18n.Mark(`lambda:UpdateFunctionCode: overwrite the code of an existing Lambda function, which then runs the new code with that function's already-attached execution role.`),
		required:  []string{"lambda:UpdateFunctionCode"},
		reference: rhinoRef,
	},

	// ── Direct IAM principal / policy mutation ───────────────────────────
	// Each is a documented vector on its own once Resource is "*".
	{
		method:    "CreateNewPolicyVersion",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:CreatePolicyVersion: set a new default version on a customer-managed policy — e.g. a permissive "*"/"*" version on a policy already attached to the caller.`),
		required:  []string{"iam:CreatePolicyVersion"},
		reference: rhinoRef,
	},
	{
		method:    "CreateAccessKey",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:CreateAccessKey: mint long-lived access keys for any other IAM user, gaining that user's permissions.`),
		required:  []string{"iam:CreateAccessKey"},
		reference: rhinoRef,
	},
	{
		method:    "CreateLoginProfile",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:CreateLoginProfile: set a console password on an IAM user that has none, gaining console access as that user.`),
		required:  []string{"iam:CreateLoginProfile"},
		reference: rhinoRef,
	},
	{
		method:    "UpdateLoginProfile",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:UpdateLoginProfile: reset the console password of another IAM user and sign in as them.`),
		required:  []string{"iam:UpdateLoginProfile"},
		reference: rhinoRef,
	},
	{
		method:    "AttachUserPolicy",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:AttachUserPolicy: attach a managed policy (e.g. AdministratorAccess) to any IAM user, including the caller.`),
		required:  []string{"iam:AttachUserPolicy"},
		reference: rhinoRef,
	},
	{
		method:    "AttachGroupPolicy",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:AttachGroupPolicy: attach a managed policy to a group the caller belongs to.`),
		required:  []string{"iam:AttachGroupPolicy"},
		reference: rhinoRef,
	},
	{
		method:    "AttachRolePolicy",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:AttachRolePolicy: attach a managed policy to any role the caller can assume.`),
		required:  []string{"iam:AttachRolePolicy"},
		reference: rhinoRef,
	},
	{
		method:    "PutUserPolicy",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:PutUserPolicy: add an inline admin policy to any IAM user, including the caller.`),
		required:  []string{"iam:PutUserPolicy"},
		reference: rhinoRef,
	},
	{
		method:    "PutGroupPolicy",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:PutGroupPolicy: add an inline admin policy to a group the caller belongs to.`),
		required:  []string{"iam:PutGroupPolicy"},
		reference: rhinoRef,
	},
	{
		method:    "PutRolePolicy",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:PutRolePolicy: add an inline admin policy to any role the caller can assume.`),
		required:  []string{"iam:PutRolePolicy"},
		reference: rhinoRef,
	},
	{
		method:    "AddUserToGroup",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:AddUserToGroup: add the caller (or a controlled user) to a more privileged group.`),
		required:  []string{"iam:AddUserToGroup"},
		reference: rhinoRef,
	},
	{
		method:    "UpdateRolePolicyToAssumeIt",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`iam:UpdateAssumeRolePolicy: rewrite a role's trust policy to allow the caller to assume it (sts:AssumeRole), then take on its permissions.`),
		required:  []string{"iam:UpdateAssumeRolePolicy"},
		reference: rhinoRef,
	},
	{
		method:    "UpdateExistingGlueDevEndpoint",
		severity:  PrivescNotable,
		summary:   i18n.Mark(`glue:UpdateDevEndpoint: change the SSH key on an existing Glue dev endpoint and connect to it as the endpoint's role.`),
		required:  []string{"glue:UpdateDevEndpoint"},
		reference: rhinoRef,
	},
}

// DetectPrivesc returns the privilege-escalation techniques enabled by
// result's action union, most severe first, then by method name. It never
// invents actions: a technique matches only when every one of its required
// actions is literally present in result.Actions.
func DetectPrivesc(result Result) []PrivescFinding {
	have := make(map[string]struct{}, len(result.Actions))
	for _, a := range result.Actions {
		have[a] = struct{}{}
	}

	var findings []PrivescFinding
	for _, tech := range privescTechniques {
		if !hasAll(have, tech.required) {
			continue
		}

		contributors := make(map[string]struct{})
		for rt, acts := range result.PerResource {
			for _, a := range acts {
				if sliceContains(tech.required, a) {
					contributors[rt] = struct{}{}
				}
			}
		}

		actions := append([]string(nil), tech.required...)
		sort.Strings(actions)

		findings = append(findings, PrivescFinding{
			Method:    tech.method,
			Severity:  tech.severity,
			Summary:   tech.summary,
			Actions:   actions,
			Resources: sortedKeys(contributors),
			Reference: tech.reference,
		})
	}

	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Severity != findings[j].Severity {
			return findings[i].Severity == PrivescHigh
		}
		return findings[i].Method < findings[j].Method
	})
	return findings
}

func hasAll(have map[string]struct{}, want []string) bool {
	for _, w := range want {
		if _, ok := have[w]; !ok {
			return false
		}
	}
	return true
}

func sliceContains(haystack []string, needle string) bool {
	for _, h := range haystack {
		if h == needle {
			return true
		}
	}
	return false
}

func sortedKeys(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
