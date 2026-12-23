package parser

import "testing"

func TestPlannedRefIndexResolve(t *testing.T) {
	x := plannedRefIndex{}
	for _, a := range []string{
		`aws_kinesis_stream.one`,
		`aws_kinesis_stream.s["a.b"]`, `aws_kinesis_stream.s["c.d"]`,
		`aws_kinesis_stream.solo[0]`,
		`module.m["eu"].aws_kinesis_stream.s`, `module.m["us"].aws_kinesis_stream.s`,
		`module.n["x.y"].aws_kinesis_stream.k["p"]`, `module.n["x.y"].aws_kinesis_stream.k["q"]`,
	} {
		x.add(a)
	}
	cases := []struct{ child, ref, want string }{
		{`aws_kinesis_stream_consumer.c`, `aws_kinesis_stream.one`, `aws_kinesis_stream.one`},
		{`aws_kinesis_stream_consumer.c`, `aws_kinesis_stream.s["a.b"]`, `aws_kinesis_stream.s["a.b"]`},
		{`aws_kinesis_stream_consumer.c["z"]`, `aws_kinesis_stream.s["c.d"]`, `aws_kinesis_stream.s["c.d"]`},
		{`aws_kinesis_stream_consumer.c`, `aws_kinesis_stream.s`, ``},                              // two instances: unresolved
		{`aws_kinesis_stream_consumer.c`, `aws_kinesis_stream.s["zz"]`, ``},                        // no such instance
		{`aws_kinesis_stream_consumer.c`, `aws_kinesis_stream.solo`, `aws_kinesis_stream.solo[0]`}, // single instance
		{`module.m["us"].aws_kinesis_stream_consumer.c`, `module.m.aws_kinesis_stream.s`, `module.m["us"].aws_kinesis_stream.s`},
		{`module.n["x.y"].aws_kinesis_stream_consumer.c`, `module.n.aws_kinesis_stream.k["q"]`, `module.n["x.y"].aws_kinesis_stream.k["q"]`},
		{`module.n["x.y"].aws_kinesis_stream_consumer.c`, `module.n.aws_kinesis_stream.k`, ``},
		{`aws_kinesis_stream_consumer.c`, `module.m.aws_kinesis_stream.s`, ``}, // another module: not this one's reference
	}
	for _, c := range cases {
		got, ok := x.resolve(c.child, c.ref)
		if (c.want == "") == ok || got != c.want {
			t.Errorf("resolve(%s, %s) = %q, %v; want %q", c.child, c.ref, got, ok, c.want)
		}
	}
	if got := plannedModulePrefix(`module.a["k.1"].module.b[0].data.aws_x.y`); got != `module.a["k.1"].module.b[0].` {
		t.Errorf("plannedModulePrefix = %q", got)
	}
}
