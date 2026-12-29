package parser

import (
	"math"
	"testing"

	"github.com/rulssss/cloudcosttree/cli/pkg/model"
)

func TestWeeklyCron(t *testing.T) {
	const day = 24 * 60
	for _, tc := range []struct {
		expr string
		unix bool
		want []int // nil: not read
	}{
		{"cron(0 9 ? * MON-FRI *)", false, []int{day + 540, 2*day + 540, 3*day + 540, 4*day + 540, 5*day + 540}},
		{"cron(30 18 ? * 1,7 *)", false, []int{18*60 + 30, 6*day + 18*60 + 30}},
		{"0 9 * * 1", true, []int{day + 540}},
		{"0 9 * * 0,7", true, []int{540}},
		{"cron(0 9 * * ? *)", false, []int{540, day + 540, 2*day + 540, 3*day + 540, 4*day + 540, 5*day + 540, 6*day + 540}},
		{"cron(0/5 9 ? * MON *)", false, nil},
		{"cron(0 * ? * MON *)", false, nil},
		{"cron(0 9 1 * ? *)", false, nil},
		{"cron(0 9 L * ? *)", false, nil},
		{"cron(0 9 ? 1 MON *)", false, nil},
		{"cron(0 9 ? * MON 2026)", false, nil},
		{"cron(0 9 ? * MON#1 *)", false, nil},
		{"cron(0 9 ? * FRI-MON *)", false, nil},
		{"cron(0 24 ? * MON *)", false, nil},
		{"rate(12 hours)", false, nil},
		{"at(2026-01-01T00:00:00)", false, nil},
		{"0 9 * * 1", false, nil},
		{"cron(0 9 ? * MON *)", true, nil},
		{"", false, nil},
	} {
		got, ok := weeklyCron(tc.expr, tc.unix)
		if ok != (tc.want != nil) || len(got) != len(tc.want) {
			t.Errorf("%q: %v, %v; want %v", tc.expr, got, ok, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%q: %v, want %v", tc.expr, got, tc.want)
			}
		}
	}
}

func TestStopScheduleHours(t *testing.T) {
	type rule struct {
		expr, zone string
		start      bool
	}
	for name, tc := range map[string]struct {
		rules []rule
		week  float64 // hours running a week, 0: not read
	}{
		"business hours":            {[]rule{{"cron(0 9 ? * MON-FRI *)", "", true}, {"cron(0 18 ? * MON-FRI *)", "UTC", false}}, 45},
		"over midnight and weekend": {[]rule{{"cron(0 22 ? * SAT *)", "", true}, {"cron(0 6 ? * MON *)", "", false}}, 32},
		"nightly stop, one start":   {[]rule{{"cron(0 8 ? * MON *)", "", true}, {"cron(0 20 * * ? *)", "", false}}, 12},
		"no start":                  {[]rule{{"cron(0 18 ? * MON-FRI *)", "", false}}, 0},
		"no stop":                   {[]rule{{"cron(0 9 ? * MON-FRI *)", "", true}}, 0},
		"two time zones":            {[]rule{{"cron(0 9 ? * MON *)", "America/New_York", true}, {"cron(0 18 ? * MON *)", "", false}}, 0},
		"one can't be read":         {[]rule{{"cron(0 9 ? * MON *)", "", true}, {"cron(0 18 ? * MON *)", "", false}, {"rate(1 day)", "", false}}, 0},
		"both at once":              {[]rule{{"cron(0 9 ? * MON *)", "", true}, {"cron(0 9 ? * MON *)", "", false}}, 0},
	} {
		var s stopSchedule
		for _, r := range tc.rules {
			s.add(r.expr, r.zone, false, r.start)
		}
		got, ok := s.hoursPerMonth()
		if want := tc.week / 168 * 730; ok != (tc.week > 0) || math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: %v, %v; want %v", name, got, ok, want)
		}
	}
}

func TestStopSchedulesInAPlan(t *testing.T) {
	sched := func(name, call, input, expr, state string) string {
		return `{"address":"aws_scheduler_schedule.` + name + `","type":"aws_scheduler_schedule","name":"` + name + `","values":{"state":"` + state + `","schedule_expression":"` + expr + `","schedule_expression_timezone":"UTC","target":[{"arn":"arn:aws:scheduler:::aws-sdk:` + call + `"` + input + `}]}},`
	}
	conf := func(name, ref string) string {
		return `{"address":"aws_scheduler_schedule.` + name + `","type":"aws_scheduler_schedule","expressions":{"target":[{"arn":{},"input":{"references":[` + ref + `]}}]}},`
	}
	const on, off = "cron(0 9 ? * MON-FRI *)", "cron(0 18 ? * MON-FRI *)"
	got := infraFromShowJSON(t, `{"planned_values": {"root_module": {"resources": [`+
		// By the identifier in the input.
		sched("on", "rds:startDBInstance", `,"input":"{\"DbInstanceIdentifier\":\"named\"}"`, on, "ENABLED")+
		sched("off", "rds:stopDBInstance", `,"input":"{\"DbInstanceIdentifier\":\"named\"}"`, off, "ENABLED")+
		// By reference: the input is unknown.
		sched("on_ref", "rds:startDBInstance", ``, on, "ENABLED")+
		sched("off_ref", "rds:stopDBInstance", ``, off, "ENABLED")+
		// The stop is disabled.
		sched("on_dis", "rds:startDBInstance", `,"input":"{\"DbInstanceIdentifier\":\"always\"}"`, on, "ENABLED")+
		sched("off_dis", "rds:stopDBInstance", `,"input":"{\"DbInstanceIdentifier\":\"always\"}"`, off, "DISABLED")+
		sched("on_ec2", "ec2:startInstances", ``, on, "ENABLED")+
		sched("off_ec2", "ec2:stopInstances", ``, off, "ENABLED")+
		sched("on_cl", "rds:startDBCluster", `,"input":"{\"DbClusterIdentifier\":\"aurora\"}"`, on, "ENABLED")+
		sched("off_cl", "rds:stopDBCluster", `,"input":"{\"DbClusterIdentifier\":\"aurora\"}"`, off, "ENABLED")+`
 {"address":"aws_db_instance.named","type":"aws_db_instance","name":"named","values":{"identifier":"named","instance_class":"db.t4g.micro","engine":"postgres","allocated_storage":20}},
 {"address":"aws_db_instance.by_ref[0]","type":"aws_db_instance","name":"by_ref","values":{"instance_class":"db.t4g.micro","engine":"postgres","allocated_storage":20}},
 {"address":"aws_db_instance.by_ref[1]","type":"aws_db_instance","name":"by_ref","values":{"instance_class":"db.t4g.micro","engine":"postgres","allocated_storage":20}},
 {"address":"aws_db_instance.always","type":"aws_db_instance","name":"always","values":{"identifier":"always","instance_class":"db.t4g.micro","engine":"postgres","allocated_storage":20}},
 {"address":"aws_instance.a","type":"aws_instance","name":"a","values":{"instance_type":"t3.micro"}},
 {"address":"aws_instance.b","type":"aws_instance","name":"b","values":{"instance_type":"t3.micro"}},
 {"address":"aws_instance.c","type":"aws_instance","name":"c","values":{"instance_type":"t3.micro"}},
 {"address":"aws_rds_cluster.c","type":"aws_rds_cluster","name":"c","values":{"cluster_identifier":"aurora","engine":"aurora-postgresql"}},
 {"address":"aws_rds_cluster_instance.i","type":"aws_rds_cluster_instance","name":"i","values":{"instance_class":"db.t4g.medium","engine":"aurora-postgresql"}},
 {"address":"aws_ecs_service.web","type":"aws_ecs_service","name":"web","values":{"name":"web","launch_type":"FARGATE","desired_count":1}},
 {"address":"aws_ecs_service.api","type":"aws_ecs_service","name":"api","values":{"name":"api","launch_type":"FARGATE","desired_count":1}},
 {"address":"aws_appautoscaling_target.t","type":"aws_appautoscaling_target","name":"t","values":{"service_namespace":"ecs"}},
 {"address":"aws_appautoscaling_scheduled_action.up","type":"aws_appautoscaling_scheduled_action","name":"up","values":{"service_namespace":"ecs","schedule":"`+on+`","scalable_target_action":[{"min_capacity":"1","max_capacity":"2"}]}},
 {"address":"aws_appautoscaling_scheduled_action.down","type":"aws_appautoscaling_scheduled_action","name":"down","values":{"service_namespace":"ecs","schedule":"`+off+`","scalable_target_action":[{"min_capacity":"0","max_capacity":"0"}]}},
 {"address":"aws_appautoscaling_scheduled_action.api_up","type":"aws_appautoscaling_scheduled_action","name":"api_up","values":{"service_namespace":"ecs","resource_id":"service/main/api","schedule":"`+on+`","scalable_target_action":[{"min_capacity":2,"max_capacity":4}]}},
 {"address":"aws_appautoscaling_scheduled_action.api_down","type":"aws_appautoscaling_scheduled_action","name":"api_down","values":{"service_namespace":"ecs","resource_id":"service/main/api","schedule":"`+off+`","scalable_target_action":[{"min_capacity":1,"max_capacity":1}]}},
 {"address":"aws_autoscaling_group.g","type":"aws_autoscaling_group","name":"g","values":{"name":"g","min_size":1,"max_size":2,"desired_capacity":1}},
 {"address":"aws_autoscaling_schedule.up","type":"aws_autoscaling_schedule","name":"up","values":{"autoscaling_group_name":"g","recurrence":"0 9 * * 1-5","min_size":1,"max_size":2}},
 {"address":"aws_autoscaling_schedule.down","type":"aws_autoscaling_schedule","name":"down","values":{"autoscaling_group_name":"g","recurrence":"0 18 * * 1-5","min_size":0,"max_size":0}}
]}}, "configuration": {"root_module": {"resources": [`+
		conf("on_ref", `"aws_db_instance.by_ref[1].identifier","aws_db_instance.by_ref[1]","aws_db_instance.by_ref"`)+
		conf("off_ref", `"aws_db_instance.by_ref[1].identifier","aws_db_instance.by_ref[1]","aws_db_instance.by_ref"`)+
		conf("on_ec2", `"aws_instance.a.id","aws_instance.a","aws_instance.b.id","aws_instance.b"`)+
		conf("off_ec2", `"aws_instance.a.id","aws_instance.a","aws_instance.b.id","aws_instance.b"`)+`
 {"address":"aws_rds_cluster_instance.i","type":"aws_rds_cluster_instance","expressions":{"cluster_identifier":{"references":["aws_rds_cluster.c.id","aws_rds_cluster.c"]}}},
 {"address":"aws_appautoscaling_target.t","type":"aws_appautoscaling_target","expressions":{"resource_id":{"references":["aws_ecs_cluster.m.name","aws_ecs_cluster.m","aws_ecs_service.web.name","aws_ecs_service.web"]}}},
 {"address":"aws_appautoscaling_scheduled_action.up","type":"aws_appautoscaling_scheduled_action","expressions":{"resource_id":{"references":["aws_appautoscaling_target.t.resource_id","aws_appautoscaling_target.t"]}}},
 {"address":"aws_appautoscaling_scheduled_action.down","type":"aws_appautoscaling_scheduled_action","expressions":{"resource_id":{"references":["aws_appautoscaling_target.t.resource_id","aws_appautoscaling_target.t"]}}}
]}}}`)
	business := 45.0 / 168 * 730
	for address, want := range map[string]float64{
		"aws_db_instance.named":      business,
		"aws_db_instance.by_ref[0]":  0,
		"aws_db_instance.by_ref[1]":  business,
		"aws_db_instance.always":     0,
		"aws_instance.a":             business,
		"aws_instance.b":             business,
		"aws_instance.c":             0,
		"aws_rds_cluster.c":          business,
		"aws_rds_cluster_instance.i": business,
		"aws_ecs_service.web":        business,
		"aws_ecs_service.api":        0, // never reaches zero
		"aws_autoscaling_group.g":    business,
	} {
		r, ok := got[address]
		if !ok {
			t.Errorf("%s is missing", address)
			continue
		}
		if math.Abs(r.HoursPerMonth-want) > 1e-9 || r.ScheduledHours != (want > 0) {
			t.Errorf("%s: %v hours (scheduled %v), want %v", address, r.HoursPerMonth, r.ScheduledHours, want)
		}
	}
}

// State and a Pulumi stack know every identifier, so nothing is by reference.
func TestStopSchedulesInStateAndPulumi(t *testing.T) {
	business := 45.0 / 168 * 730
	state, err := loadTerraformStateBytes([]byte(`{"version":4,"resources":[
 {"mode":"managed","type":"aws_db_instance","name":"d","instances":[{"attributes":{"identifier":"d","instance_class":"db.t4g.micro","engine":"postgres","allocated_storage":20}}]},
 {"mode":"managed","type":"aws_instance","name":"i","instances":[{"attributes":{"id":"i-1","instance_type":"t3.micro"}}]},
 {"mode":"managed","type":"aws_autoscaling_group","name":"g","instances":[{"attributes":{"name":"g","min_size":1,"max_size":2,"desired_capacity":1}}]},
 {"mode":"managed","type":"aws_scheduler_schedule","name":"s","instances":[
  {"index_key":0,"attributes":{"schedule_expression":"cron(0 9 ? * MON-FRI *)","target":[{"arn":"arn:aws:scheduler:::aws-sdk:rds:startDBInstance","input":"{\"DbInstanceIdentifier\":\"d\"}"}]}},
  {"index_key":1,"attributes":{"schedule_expression":"cron(0 18 ? * MON-FRI *)","target":[{"arn":"arn:aws:scheduler:::aws-sdk:rds:stopDBInstance","input":"{\"DbInstanceIdentifier\":\"d\"}"}]}},
  {"index_key":2,"attributes":{"schedule_expression":"cron(0 9 ? * MON-FRI *)","target":[{"arn":"arn:aws:scheduler:::aws-sdk:ec2:startInstances","input":"{\"InstanceIds\":[\"i-1\"]}"}]}},
  {"index_key":3,"attributes":{"schedule_expression":"cron(0 18 ? * MON-FRI *)","target":[{"arn":"arn:aws:scheduler:::aws-sdk:ec2:stopInstances","input":"{\"InstanceIds\":[\"i-1\"]}"}]}}]},
 {"mode":"managed","type":"aws_autoscaling_schedule","name":"a","instances":[
  {"index_key":0,"attributes":{"autoscaling_group_name":"g","recurrence":"0 9 * * 1-5","min_size":-1,"max_size":-1,"desired_capacity":1}},
  {"index_key":1,"attributes":{"autoscaling_group_name":"g","recurrence":"0 18 * * 1-5","min_size":0,"max_size":2,"desired_capacity":0}}]}
]}`))
	if err != nil {
		t.Fatal(err)
	}
	pulumi, err := loadPulumiBytes([]byte(`{"deployment":{"resources":[
 {"urn":"urn:pulumi:s::p::aws:rds/instance:Instance::d","type":"aws:rds/instance:Instance","custom":true,"inputs":{"instanceClass":"db.t4g.micro","engine":"postgres","allocatedStorage":20},"outputs":{"id":"db-X","identifier":"d"}},
 {"urn":"urn:pulumi:s::p::aws:scheduler/schedule:Schedule::on","type":"aws:scheduler/schedule:Schedule","custom":true,"inputs":{"scheduleExpression":"cron(0 9 ? * MON-FRI *)","target":{"arn":"arn:aws:scheduler:::aws-sdk:rds:startDBInstance","input":"{\"DbInstanceIdentifier\":\"d\"}"}},"outputs":{}},
 {"urn":"urn:pulumi:s::p::aws:scheduler/schedule:Schedule::off","type":"aws:scheduler/schedule:Schedule","custom":true,"inputs":{"scheduleExpression":"cron(0 18 ? * MON-FRI *)","target":{"arn":"arn:aws:scheduler:::aws-sdk:rds:stopDBInstance","input":"{\"DbInstanceIdentifier\":\"d\"}"}},"outputs":{}},
 {"urn":"urn:pulumi:s::p::aws:ecs/service:Service::w","type":"aws:ecs/service:Service","custom":true,"inputs":{"launchType":"FARGATE","desiredCount":1},"outputs":{"name":"w"}},
 {"urn":"urn:pulumi:s::p::aws:appautoscaling/scheduledAction:ScheduledAction::up","type":"aws:appautoscaling/scheduledAction:ScheduledAction","custom":true,"inputs":{"serviceNamespace":"ecs","resourceId":"service/c/w","schedule":"cron(0 9 ? * MON-FRI *)","scalableTargetAction":{"minCapacity":1,"maxCapacity":2}},"outputs":{}},
 {"urn":"urn:pulumi:s::p::aws:appautoscaling/scheduledAction:ScheduledAction::down","type":"aws:appautoscaling/scheduledAction:ScheduledAction","custom":true,"inputs":{"serviceNamespace":"ecs","resourceId":"service/c/w","schedule":"cron(0 18 ? * MON-FRI *)","scalableTargetAction":{"minCapacity":0,"maxCapacity":0}},"outputs":{}}
]}}`))
	if err != nil {
		t.Fatal(err)
	}
	for format, resources := range map[string][]model.Resource{"state": state.Resources, "pulumi": pulumi.Resources} {
		found := 0
		for _, r := range flattenResources(resources) {
			switch r.Name {
			case "d", "i", "g", "w":
				found++
				if math.Abs(r.HoursPerMonth-business) > 1e-9 || !r.ScheduledHours {
					t.Errorf("%s %s (%s): %v hours, want %v", format, r.Name, r.Type, r.HoursPerMonth, business)
				}
			}
		}
		if want := map[string]int{"state": 3, "pulumi": 2}[format]; found != want {
			t.Errorf("%s: %d resources checked, want %d", format, found, want)
		}
	}
}
