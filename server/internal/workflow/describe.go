package workflow

import (
	"fmt"
	"html"
	"sort"
	"strings"
)

// Describe derives documentation from the executable definition, avoiding a
// separately maintained stage chart that can drift from dispatch policy.
func Describe(release Release) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# %s@%s\n\n", release.Definition.Name, release.Definition.Version)
	out.WriteString("流程与条件根据已发布 YAML 生成。\n\n| 阶段 | 角色 | 人工确认的结果 | 必需产物 |\n|---|---|---|---|\n")
	keys := make([]string, 0, len(release.Definition.Stages))
	for key := range release.Definition.Stages {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	escape := func(s string) string { return strings.ReplaceAll(html.EscapeString(s), "|", "&#124;") }
	for _, key := range keys {
		stage := release.Definition.Stages[key]
		gates := []string{}
		for _, o := range stage.ApprovalOutcomes {
			gates = append(gates, string(o))
		}
		if len(stage.ApprovalWhen) > 0 {
			fields := []string{}
			for field, value := range stage.ApprovalWhen {
				fields = append(fields, field+"="+value)
			}
			sort.Strings(fields)
			gates = append(gates, strings.Join(fields, " & "))
		}
		if stage.ReworkApprovalAfter > 0 {
			gates = append(gates, fmt.Sprintf("rework 第 %d 次起", stage.ReworkApprovalAfter))
		}
		fmt.Fprintf(&out, "| %s | %s | %s | %s |\n", escape(stage.Title), stage.Role, strings.Join(gates, ", "), strings.Join(stage.RequiredArtifacts, ", "))
	}
	out.WriteString("\n```mermaid\nflowchart TD\n  workflow_done([交付完成])\n")
	for _, key := range keys {
		stage := release.Definition.Stages[key]
		fmt.Fprintf(&out, "  stage_%s[\"%s · %s\"]\n", key, escape(stage.Title), stage.Role)
	}
	for _, key := range keys {
		if decline := release.Definition.Stages[key].DeclineNext; decline != "" {
			next := "stage_" + decline
			if decline == "$done" {
				next = "workflow_done"
			}
			fmt.Fprintf(&out, "  stage_%s -->|decline| %s\n", key, next)
		}
		for _, transition := range release.Definition.Stages[key].Transitions {
			labels := []string{string(transition.Outcome)}
			conditions := make([]string, 0, len(transition.When))
			for field, value := range transition.When {
				conditions = append(conditions, field+"="+value)
			}
			sort.Strings(conditions)
			labels = append(labels, conditions...)
			next := "stage_" + transition.Next
			if transition.Next == "$done" {
				next = "workflow_done"
			}
			fmt.Fprintf(&out, "  stage_%s -->|\"%s\"| %s\n", key, escape(strings.Join(labels, " · ")), next)
		}
	}
	out.WriteString("```\n\n图中的 completed/需确认结果必须先满足该阶段动作和人工卡点；blocked/failed 不自动推进。\n")
	return out.String()
}
