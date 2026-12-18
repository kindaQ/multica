---
name: multica-managed-workflows
description: "处理工作流任务与用户回复。"
user-invocable: false
allowed-tools: Bash(multica *)
---

# 工作流执行

## 会话任务

普通聊天直接回复。用户要求记录任务时，使用任务接口创建并分配目标小队，同一任务只启动一次。

普通聊天中处理已有流程的用户意见时，使用 `multica workflow list` 和 `multica workflow get` 查询当前阶段，再用 `multica workflow human-response` 登记真实用户消息、审阅版本和意见。具体参数读取对应命令帮助。

## 当前阶段

使用 `multica workflow context` 查看当前阶段要求、有效成果和用户原文，按需读取本阶段技能及参考文档。最终返回本轮要求的结果 JSON；专业工作与用户决定的格式见 workflow-stage。

保留真实来源、所审阅版本和仍有效的决定。用户补充文档时读取变化并合并有效内容。缺少必要信息或执行条件时，说明具体问题及已完成部分。

只完成本阶段工作，不自行派发后续阶段、修改任务负责人或状态、发送阶段评论与通知。
