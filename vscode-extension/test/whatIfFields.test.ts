import { describe, expect, it } from "vitest";
import { fieldsFor } from "../src/whatIf";

describe("fieldsFor", () => {
  it("offers the Fargate task size on ECS services and task definitions", () => {
    for (const type of ["ecs_service", "ECS_SERVICE", "ecs_task_definition"]) {
      const keys = fieldsFor(type).map((f) => f.key);
      expect(keys).toContain("ecs-vcpu");
      expect(keys).toContain("ecs-memory");
    }
  });

  it("doesn't offer it elsewhere", () => {
    expect(fieldsFor("lambda_function").map((f) => f.key)).not.toContain("ecs-vcpu");
  });
});
