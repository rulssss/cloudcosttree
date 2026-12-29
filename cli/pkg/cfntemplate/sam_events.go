package cfntemplate

import (
	"slices"
	"strings"
)

// samTarget is what the events of a function or a state machine start.
type samTarget struct {
	id        string
	ref, arn  any
	isMachine bool
}

func ref(id string) map[string]any    { return map[string]any{"Ref": id} }
func getAtt(id string) map[string]any { return map[string]any{"Fn::GetAtt": []any{id, "Arn"}} }

// events adds what SAM makes for the events of a function or a state
// machine, and the permissions they need to its role.
func (s *samExpander) events(to samTarget, props map[string]any, role *samRole, tags []any) {
	events, _ := props["Events"].(map[string]any)
	for _, name := range sortedKeys(events) {
		e, _ := events[name].(map[string]any)
		p, _ := e["Properties"].(map[string]any)
		kind, _ := e["Type"].(string)
		id := to.id + name
		switch kind {
		case "Schedule", "CloudWatchEvent", "EventBridgeRule":
			s.rule(id, kind, to, p, props, tags)
		case "ScheduleV2":
			s.schedule(id, to, p, tags)
		case "Api":
			if to.isMachine {
				s.startRole(id+"Role", "apigateway", to, props, tags)
				continue
			}
			s.permission(id+"Permission"+s.apiSuffix(p["RestApiId"]), to, "apigateway.amazonaws.com")
		}
		if to.isMachine {
			continue
		}
		switch kind {
		case "HttpApi":
			s.permission(id+"Permission", to, "apigateway.amazonaws.com")
		case "S3":
			s.permission(id+"Permission", to, "s3.amazonaws.com")
			s.notify(p["Bucket"], func(bucket map[string]any) {
				config := child(bucket, "NotificationConfiguration")
				was, _ := config["LambdaConfigurations"].([]any)
				config["LambdaConfigurations"] = append(slices.Clone(was), map[string]any{"Event": p["Events"], "Function": to.arn})
			})
		case "Cognito":
			s.permission(to.id+"CognitoPermission", to, "cognito-idp.amazonaws.com")
			s.notify(p["UserPool"], func(pool map[string]any) {
				triggers, ok := p["Trigger"].([]any)
				if !ok {
					triggers = []any{p["Trigger"]}
				}
				config := child(pool, "LambdaConfig")
				for _, t := range triggers {
					if t, ok := t.(string); ok {
						config[t] = to.arn
					}
				}
			})
		case "SNS":
			s.topic(id, to, p, role, tags)
		case "AlexaSkill":
			s.permission(id+"Permission", to, "alexa-appkit.amazon.com")
		case "IoTRule":
			s.permission(id+"Permission", to, "iot.amazonaws.com")
			payload := pick(p, "Sql", "AwsIotSqlVersion")
			payload["Actions"] = []any{map[string]any{"Lambda": map[string]any{"FunctionArn": to.arn}}}
			s.generate(id, "AWS::IoT::TopicRule", map[string]any{"TopicRulePayload": payload}, tags)
		case "CloudWatchLogs":
			s.permission(id+"Permission", to, "logs.amazonaws.com")
			filter := pick(p, "LogGroupName", "FilterPattern")
			filter["DestinationArn"] = to.arn
			s.generate(id, "AWS::Logs::SubscriptionFilter", filter, nil)
		default:
			s.poll(id, kind, to, p, role)
		}
	}
}

func (s *samExpander) permission(id string, to samTarget, principal string) {
	s.generate(id, "AWS::Lambda::Permission", map[string]any{
		"Action": "lambda:InvokeFunction", "FunctionName": to.ref, "Principal": principal,
	}, nil)
}

// startRole adds the role with which a service starts a state machine.
func (s *samExpander) startRole(id, service string, to samTarget, props map[string]any, tags []any) map[string]any {
	r := &samRole{}
	r.allow(id+"StartExecutionPolicy", statement(to.arn, "states:StartExecution"))
	s.generateRole(id, service, r, pick(props, "PermissionsBoundary"), tags)
	return getAtt(id)
}

// apiSuffix is the end of the logical ID of an Api event's permission.
func (s *samExpander) apiSuffix(api any) string {
	if m, ok := api.(map[string]any); ok {
		api = m["Ref"]
	}
	if api == nil {
		api = implicitAPI
	}
	id, _ := api.(string)
	kind, props := samType(s.in[id])
	stage, _ := props["StageName"].(string)
	switch {
	case kind != "Api":
		return "AllStages"
	case stage == "" || s.computedStages[id]:
		return "Stage"
	case isAlphanumeric(stage):
		return stage
	}
	return samHash(stage)
}

func (s *samExpander) rule(id, kind string, to samTarget, p, props map[string]any, tags []any) {
	rule := pick(p, "Description", "EventBusName", "State")
	rename(rule, p, "Schedule", "ScheduleExpression")
	rename(rule, p, "Pattern", "EventPattern")
	name := "RuleName"
	if kind == "Schedule" {
		name = "Name"
	}
	rename(rule, p, name, "Name")
	if p["Enabled"] != nil {
		rule["State"] = "DISABLED"
		if s.isTrue(p["Enabled"]) {
			rule["State"] = "ENABLED"
		}
	}
	target := pick(p, "Input", "InputPath", "InputTransformer", "RetryPolicy")
	target["Arn"], target["Id"] = to.arn, id+"Target"
	if to.isMachine {
		target["RoleArn"] = p["RoleArn"]
		if p["RoleArn"] == nil {
			target["RoleArn"] = s.startRole(id+"Role", "events", to, props, tags)
		}
	} else {
		s.permission(id+"Permission", to, "events.amazonaws.com")
	}
	if queue, made := s.deadLetters(id, p, tags); queue != nil {
		target["DeadLetterConfig"] = map[string]any{"Arn": queue}
		if made != "" {
			s.queuePolicy(id+"QueuePolicy", ref(made), queue, "events.amazonaws.com")
		}
	}
	rule["Targets"] = []any{target}
	s.generate(id, "AWS::Events::Rule", rule, nil)
}

func (s *samExpander) schedule(id string, to samTarget, p map[string]any, tags []any) {
	schedule := pick(p, "Description", "EndDate", "FlexibleTimeWindow", "GroupName", "KmsKeyArn", "Name",
		"ScheduleExpression", "ScheduleExpressionTimezone", "StartDate", "State")
	if schedule["Name"] == nil && !s.isTrue(p["OmitName"]) {
		schedule["Name"] = id
	}
	if schedule["FlexibleTimeWindow"] == nil {
		schedule["FlexibleTimeWindow"] = map[string]any{"Mode": "OFF"}
	}
	target := pick(p, "Input", "RetryPolicy", "RoleArn")
	target["Arn"] = to.arn
	queue, _ := s.deadLetters(id, p, tags)
	if queue != nil {
		target["DeadLetterConfig"] = map[string]any{"Arn": queue}
	}
	if target["RoleArn"] == nil {
		r := &samRole{}
		if to.isMachine {
			r.allow(id+"StartExecutionPolicy", statement(to.arn, "states:StartExecution"))
		} else {
			r.allow(id+"LambdaPolicy", statement(to.arn, "lambda:InvokeFunction"))
		}
		if queue != nil {
			r.allow(id+"SQSPolicy", statement(queue, "sqs:SendMessage"))
		}
		s.generateRole(id+"Role", "scheduler", r, pick(p, "PermissionsBoundary"), tags)
		target["RoleArn"] = getAtt(id + "Role")
	}
	schedule["Target"] = target
	s.generate(id, "AWS::Scheduler::Schedule", schedule, nil)
}

// deadLetters returns the ARN of an event's dead-letter queue, and the
// queue's ID when SAM makes it.
func (s *samExpander) deadLetters(id string, p map[string]any, tags []any) (arn any, made string) {
	config, ok := p["DeadLetterConfig"].(map[string]any)
	if !ok {
		return nil, ""
	}
	if config["Arn"] != nil {
		return config["Arn"], ""
	}
	made = id + "Queue"
	if own, ok := config["QueueLogicalId"].(string); ok && own != "" {
		made = own
	}
	s.generate(made, "AWS::SQS::Queue", map[string]any{}, tags)
	return getAtt(made), made
}

func (s *samExpander) queuePolicy(id string, url, arn any, service string) {
	s.generate(id, "AWS::SQS::QueuePolicy", map[string]any{
		"Queues": []any{url},
		"PolicyDocument": map[string]any{"Version": "2012-10-17", "Statement": []any{map[string]any{
			"Effect": "Allow", "Action": "sqs:SendMessage", "Resource": arn, "Principal": map[string]any{"Service": service},
		}}},
	}, nil)
}

// topic adds a function's subscription to an SNS topic, straight or, with
// SqsSubscription, through a queue.
func (s *samExpander) topic(id string, to samTarget, p map[string]any, role *samRole, tags []any) {
	subscription := pick(p, "FilterPolicy", "FilterPolicyScope", "RedrivePolicy", "Region")
	rename(subscription, p, "Topic", "TopicArn")
	subscription["Protocol"] = "sqs"
	own, isOwn := p["SqsSubscription"].(map[string]any)
	if _, _, computed := function(own); computed {
		isOwn = false
	}
	switch {
	case isOwn:
		subscription["Endpoint"] = own["QueueArn"]
		policy, _ := own["QueuePolicyLogicalId"].(string)
		if policy == "" {
			policy = id + "QueuePolicy"
		}
		s.queuePolicy(policy, own["QueueUrl"], own["QueueArn"], "sns.amazonaws.com")
		s.poll(id+"EventSourceMapping", "SQS", to, map[string]any{"Queue": own["QueueArn"], "BatchSize": own["BatchSize"]}, role)
	case s.isTrue(p["SqsSubscription"]):
		queue := map[string]any{}
		topic, _ := p["Topic"].(map[string]any)
		topicID, _ := topic["Ref"].(string)
		if fifo := s.properties(topicID)["FifoTopic"]; s.isTrue(fifo) {
			queue["FifoQueue"] = fifo
		}
		s.generate(id+"Queue", "AWS::SQS::Queue", queue, tags)
		subscription["Endpoint"] = getAtt(id + "Queue")
		s.queuePolicy(id+"QueuePolicy", ref(id+"Queue"), getAtt(id+"Queue"), "sns.amazonaws.com")
		s.poll(id+"EventSourceMapping", "SQS", to, map[string]any{"Queue": getAtt(id + "Queue")}, role)
	default:
		subscription["Protocol"], subscription["Endpoint"] = "lambda", to.arn
		s.permission(id+"Permission", to, "sns.amazonaws.com")
	}
	s.generate(id, "AWS::SNS::Subscription", subscription, nil)
}

// notify changes the bucket or the user pool of an event, which has to be
// in the same template.
func (s *samExpander) notify(source any, change func(props map[string]any)) {
	m, _ := source.(map[string]any)
	id, _ := m["Ref"].(string)
	if r, ok := s.in[id].(map[string]any); ok {
		change(child(r, "Properties"))
	}
}

func (s *samExpander) properties(id string) map[string]any {
	r, _ := s.in[id].(map[string]any)
	p, _ := r["Properties"].(map[string]any)
	return p
}

// child returns the map at m's key, and puts one there if there is none.
// Something else written there stays, for its error to be reported.
func child(m map[string]any, key string) map[string]any {
	c, ok := m[key].(map[string]any)
	if !ok {
		c = map[string]any{}
		if m[key] == nil {
			m[key] = c
		}
	}
	return c
}

// pollSources says, for each kind of event Lambda polls, the property with
// its source and the policy its role needs.
var pollSources = map[string]struct{ source, policy string }{
	"DocumentDB":       {source: "Cluster"},
	"DynamoDB":         {"Stream", "AWSLambdaDynamoDBExecutionRole"},
	"Kinesis":          {"Stream", "AWSLambdaKinesisExecutionRole"},
	"MQ":               {source: "Broker"},
	"MSK":              {"Stream", "AWSLambdaMSKExecutionRole"},
	"SQS":              {"Queue", "AWSLambdaSQSQueueExecutionRole"},
	"SelfManagedKafka": {},
}

func (s *samExpander) poll(id, kind string, to samTarget, p map[string]any, role *samRole) {
	from, ok := pollSources[kind]
	if !ok {
		return
	}
	mapping := pick(p, "BatchSize", "BisectBatchOnFunctionError", "DestinationConfig", "Enabled", "FilterCriteria",
		"FunctionResponseTypes", "KmsKeyArn", "LoggingConfig", "MaximumBatchingWindowInSeconds", "MaximumRecordAgeInSeconds",
		"MaximumRetryAttempts", "MetricsConfig", "ParallelizationFactor", "ProvisionedPollerConfig", "Queues", "ScalingConfig",
		"SourceAccessConfigurations", "StartingPosition", "StartingPositionTimestamp", "Topics", "TumblingWindowInSeconds")
	mapping["FunctionName"] = to.ref
	rename(mapping, p, from.source, "EventSourceArn")
	if servers := p["KafkaBootstrapServers"]; servers != nil {
		mapping["SelfManagedEventSource"] = map[string]any{"Endpoints": map[string]any{"KafkaBootstrapServers": servers}}
	}
	s.generate(id, "AWS::Lambda::EventSourceMapping", mapping, nil)

	if from.policy != "" {
		role.attach(awsManagedFor + from.policy)
	}
	role.allow(id+"Policy", pollStatements(kind, p)...)
	config, _ := p["DestinationConfig"].(map[string]any)
	failure, _ := config["OnFailure"].(map[string]any)
	role.send(id, failure["Type"], failure["Destination"])
}

// pollStatements are what a function's role needs to read an event's source
// besides the managed policy: the secrets, and the network of a cluster.
func pollStatements(kind string, p map[string]any) []any {
	var out []any
	secret := func(uri any) {
		if uri != nil {
			out = append(out, statement(uri, "secretsmanager:GetSecretValue"))
		}
	}
	network := statement("*", "ec2:CreateNetworkInterface", "ec2:DescribeNetworkInterfaces", "ec2:DeleteNetworkInterface",
		"ec2:DescribeVpcs", "ec2:DescribeSubnets", "ec2:DescribeSecurityGroups")
	list, _ := p["SourceAccessConfigurations"].([]any)
	for _, item := range list {
		access, _ := item.(map[string]any)
		t, _ := access["Type"].(string)
		switch kind + " " + t {
		case "MQ BASIC_AUTH", "DocumentDB BASIC_AUTH", "MSK CLIENT_CERTIFICATE_TLS_AUTH", "SelfManagedKafka SERVER_ROOT_CA_CERTIFICATE",
			"SelfManagedKafka SASL_SCRAM_256_AUTH", "SelfManagedKafka SASL_SCRAM_512_AUTH", "SelfManagedKafka BASIC_AUTH",
			"SelfManagedKafka CLIENT_CERTIFICATE_TLS_AUTH", "SelfManagedKafka OAUTHBEARER_AUTH":
			secret(access["URI"])
		case "SelfManagedKafka VPC_SUBNET":
			out = append(out, network)
		}
	}
	const account = "${AWS::Region}:${AWS::AccountId}:"
	sub := func(arn string) any { return map[string]any{"Fn::Sub": "arn:${AWS::Partition}:" + arn} }
	switch kind {
	case "MQ":
		out = append(out, statement(p["Broker"], "mq:DescribeBroker"))
	case "DocumentDB":
		out = append(out, network, statement(p["Cluster"], "rds:DescribeDBClusters"),
			statement(sub("rds:"+account+"cluster-pg:*"), "rds:DescribeDBClusterParameters"),
			statement(sub("rds:"+account+"subgrp:*"), "rds:DescribeDBSubnetGroups"))
	case "MSK", "SelfManagedKafka":
		registry, _ := p["SchemaRegistryConfig"].(map[string]any)
		configs, _ := registry["AccessConfigs"].([]any)
		for _, c := range configs {
			c, _ := c.(map[string]any)
			secret(c["URI"])
		}
		uri := registry["SchemaRegistryURI"]
		arn, _ := uri.(string)
		if m, ok := uri.(map[string]any); ok {
			arn, _ = m["Fn::Sub"].(string)
		}
		if _, name, ok := strings.Cut(arn, ":registry/"); ok {
			out = append(out, statement(uri, "glue:GetRegistry"), statement(sub("glue:"+account+"schema/"+name+"/*"), "glue:GetSchemaVersion"))
		}
	}
	if key, ok := p["SecretsManagerKmsKeyId"].(string); ok && kind != "MSK" {
		out = append(out, statement(sub("kms:"+account+"key/"+key), "kms:Decrypt"))
	}
	return out
}

// send lets the role put an invocation's result in its destination.
func (r *samRole) send(id string, kind, destination any) {
	if destination == nil {
		return
	}
	switch kind {
	case "SQS":
		r.allow(id+"SQSPolicy", statement(destination, "sqs:SendMessage"))
	case "SNS":
		r.allow(id+"SNSPolicy", statement(destination, "sns:Publish"))
	case "Lambda":
		r.allow(id+"LambdaPolicy", statement(destination, "lambda:InvokeFunction"))
	case "EventBridge":
		r.allow(id+"EventBridgePolicy", statement(destination, "events:PutEvents"))
	case "S3", "S3Bucket":
		objects := map[string]any{"Fn::Join": []any{"/", []any{destination, "*"}}}
		r.allow(id+"S3Policy", statement(objects, "s3:PutObject"), statement(destination, "s3:ListBucket"))
	}
}
