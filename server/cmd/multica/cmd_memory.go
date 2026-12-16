package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"

	"github.com/multica-ai/multica/server/internal/cli"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
	"github.com/spf13/cobra"
)

func init() {
	memory := &cobra.Command{Use: "memory", Short: "Read and maintain project and shared workspace memories"}
	memory.GroupID = groupCore
	rootCmd.AddCommand(memory)
	for _, name := range []string{"list", "get", "save", "delete", "sources", "finish", "request"} {
		count := 1
		if name == "get" || name == "delete" || name == "sources" || name == "finish" {
			count = 2
		}
		use := name + " <scope-id>"
		if count == 2 {
			use += " <id>"
		}
		cmd := &cobra.Command{Use: use, Short: "Memory: " + name, Args: exactArgs(count), RunE: runMemory}
		cmd.Flags().Bool("workspace", false, "Use shared workspace memories; the first argument is a workspace ID")
		cmd.Flags().String("output", "json", "Output format (json)")
		switch name {
		case "list":
			cmd.Flags().String("search", "", "Search terms")
			cmd.Flags().Bool("include-deleted", false, "Include deletion records")
			cmd.Flags().Int("offset", 0, "Pagination offset")
		case "sources":
			cmd.Flags().Int("after", 0, "Read messages after sequence")
			cmd.Flags().String("task", "", "Read a related task")
			cmd.Flags().String("message", "", "Read a source message from this interaction")
		case "finish":
			cmd.Flags().String("summary", "", "Brief context for the next incremental review")
		case "save":
			cmd.Flags().String("file", "", "UTF-8 JSON memory file")
			cmd.Flags().String("id", "", "Existing memory ID to update")
			_ = cmd.MarkFlagRequired("file")
		case "delete":
			cmd.Flags().Int64("revision", 0, "Expected memory revision")
			_ = cmd.MarkFlagRequired("revision")
		case "request":
			cmd.Flags().String("text", "", "Instructions for the memory manager")
			_ = cmd.MarkFlagRequired("text")
		}
		memory.AddCommand(cmd)
	}
}
func runMemory(cmd *cobra.Command, args []string) error {
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(cmd.Context())
	defer cancel()
	path := "/api/projects/" + url.PathEscape(args[0]) + "/memories"
	shared, _ := cmd.Flags().GetBool("workspace")
	if shared {
		path = "/api/workspaces/" + url.PathEscape(args[0]) + "/shared-memories"
	}
	var out any
	switch cmd.Name() {
	case "list":
		q := url.Values{}
		search, _ := cmd.Flags().GetString("search")
		deleted, _ := cmd.Flags().GetBool("include-deleted")
		offset, _ := cmd.Flags().GetInt("offset")
		q.Set("search", search)
		q.Set("include_deleted", strconv.FormatBool(deleted))
		q.Set("offset", strconv.Itoa(offset))
		err = client.GetJSON(ctx, path+"?"+q.Encode(), &out)
	case "get":
		err = client.GetJSON(ctx, path+"/"+url.PathEscape(args[1]), &out)
	case "save":
		file, _ := cmd.Flags().GetString("file")
		data, e := os.ReadFile(file)
		if e != nil {
			return e
		}
		var body projectmemory.Write
		if e = json.Unmarshal(data, &body); e != nil {
			return e
		}
		if e = body.Validate(); e != nil {
			return e
		}
		id, _ := cmd.Flags().GetString("id")
		if id == "" {
			err = client.PostJSON(ctx, path, body, &out)
		} else {
			err = client.PutJSON(ctx, path+"/"+url.PathEscape(id), body, &out)
		}
	case "delete":
		revision, _ := cmd.Flags().GetInt64("revision")
		if revision < 1 {
			return fmt.Errorf("revision must be positive")
		}
		err = client.DeleteJSON(ctx, path+"/"+url.PathEscape(args[1])+"?revision="+strconv.FormatInt(revision, 10))
		out = map[string]bool{"deleted": err == nil}
	case "sources":
		after, _ := cmd.Flags().GetInt("after")
		task, _ := cmd.Flags().GetString("task")
		message, _ := cmd.Flags().GetString("message")
		q := url.Values{"after": {strconv.Itoa(after)}, "task_id": {task}, "message_id": {message}}
		err = client.GetJSON(ctx, path+"/jobs/"+url.PathEscape(args[1])+"/sources?"+q.Encode(), &out)
	case "finish":
		summary, _ := cmd.Flags().GetString("summary")
		err = client.PostJSON(ctx, path+"/jobs/"+url.PathEscape(args[1])+"/finish", map[string]any{"summary": summary}, &out)
	case "request":
		text, _ := cmd.Flags().GetString("text")
		err = client.PostJSON(ctx, path+"/requests", map[string]string{"request": text}, &out)
	}
	if err != nil {
		return err
	}
	return cli.PrintJSON(cmd.OutOrStdout(), out)
}
