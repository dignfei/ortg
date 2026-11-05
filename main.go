package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"ortg/base"
)

func main() {
	os.Exit(base.Run(commands(), os.Args[1:]))
}

func commands() []base.Command {
	lang := currentUserLanguage()
	return []base.Command{
		{Name: "scan", Usage: userText(lang,
			"对账并建表(无表时)",
			"Scan and create the outline table if absent",
		), Run: func(args []string) error { return printResult(Scan()) }},
		{Name: "status", Usage: userText(lang,
			"只读对账报告",
			"Show the read-only alignment report",
		), Run: func(args []string) error { return printResult(Status()) }},
		{Name: "align", Usage: userText(lang,
			"--all | 路径...  人工核对后前移指纹",
			"--all | paths...  Confirm fingerprints after manual review",
		), Run: runAlign},
		{Name: "target", Usage: "--path P --outline L | --path P --delete | --document FILE", Run: runTarget},
		{Name: "header", Usage: userText(lang,
			"[--mode build|task|\"\"] [--language zh|en] [--header TEXT]  设置维护模式、纲要语言或纲要头",
			"[--mode build|task|\"\"] [--language zh|en] [--header TEXT]  Set mode, language or outline header",
		), Run: runHeader},
		{Name: "hook", Usage: userText(lang,
			"--event session|subagent|prompt|pre|post|compact|stop  (宿主 hook 入口,读 stdin)",
			"--event session|subagent|prompt|pre|post|compact|stop  (host hook entry, reads stdin)",
		), Run: runHook},
		{Name: "mcp", Usage: userText(lang,
			"启动 stdio MCP 服务器",
			"Start the stdio MCP server",
		), Run: runMCP},
		{Name: "graph", Usage: userText(lang,
			"启动 CBM 常驻进程并刷新本仓库调用图(会话开始时 hook 在后台调用)",
			"Start the CBM daemon and refresh the repository call graph",
		), Run: func(args []string) error { return printResult(Graph()) }},
	}
}

func printResult(s string, err error) error {
	if err != nil {
		return err
	}
	fmt.Println(strings.TrimRight(s, "\n"))
	return nil
}

func runAlign(args []string) error {
	fs := flag.NewFlagSet("align", flag.ContinueOnError)
	lang := currentUserLanguage()
	all := fs.Bool("all", false, userText(lang,
		"前移全部文件",
		"Confirm all file fingerprints",
	))
	if err := fs.Parse(args); err != nil {
		return base.ErrUsage
	}
	if *all {
		return printResult(Align("all", nil))
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("%w: %s", base.ErrUsage, userText(lang,
			"align --all 或 align 路径...",
			"align --all or align paths...",
		))
	}
	return printResult(Align("paths", fs.Args()))
}

func runTarget(args []string) error {
	fs := flag.NewFlagSet("target", flag.ContinueOnError)
	lang := currentUserLanguage()
	p := fs.String("path", "", userText(lang,
		"文件路径",
		"File path",
	))
	line := fs.String("outline", "", userText(lang,
		"目标纲要行；传 = 表示纲要不变",
		"Target outline; use = to keep the current outline",
	))
	del := fs.Bool("delete", false, userText(lang,
		"标记计划删除",
		"Mark a planned deletion",
	))
	doc := fs.String("document", "", userText(lang,
		"整份纲要文档路径",
		"Path to a complete outline document",
	))
	if err := fs.Parse(args); err != nil {
		return base.ErrUsage
	}
	var text string
	if *doc != "" {
		b, err := os.ReadFile(*doc)
		if err != nil {
			return err
		}
		text = string(b)
	}
	return printResult(Target(*p, *line, *del, text))
}

func runHeader(args []string) error {
	fs := flag.NewFlagSet("header", flag.ContinueOnError)
	lang := currentUserLanguage()
	mode := fs.String("mode", "", userText(lang,
		"build 全库初始化；task 当前任务；空串恢复旧兼容行为",
		"build: full initialization; task: current task; empty: legacy behavior",
	))
	language := fs.String("language", "", userText(lang,
		"纲要描述正文语言：zh 中文；en 英文；省略保持当前配置",
		"Outline description language: zh Chinese; en English; omit to keep the current setting",
	))
	header := fs.String("header", "", userText(lang,
		"整块纲要头",
		"Complete outline header",
	))
	if err := fs.Parse(args); err != nil {
		return base.ErrUsage
	}
	var modes []string
	var selectedLanguage *string
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "mode" {
			modes = []string{*mode}
		}
		if f.Name == "language" {
			selectedLanguage = language
		}
	})
	if fs.NArg() != 0 || modes == nil && selectedLanguage == nil && *header == "" {
		return base.ErrUsage
	}
	return printResult(headerConfig(*header, nil, nil, nil, nil, nil, nil, modes, selectedLanguage, true))
}

func runHook(args []string) (err error) {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	event := fs.String("event", "", "session|subagent|prompt|pre|post|compact|stop")
	wrote := false
	defer func() {
		if r := recover(); r != nil {
			err = nil
			if *event == "stop" && !wrote {
				os.Stdout.Write([]byte("{}")) // Codex rejects an empty Stop reply
			}
		}
	}()
	if perr := fs.Parse(args); perr != nil {
		return nil
	}
	in := base.ReadHookInput(os.Stdin, time.Second)
	hostEvent := in.Event
	if hostEvent == "" {
		hostEvent = map[string]string{"session": "SessionStart", "subagent": "SubagentStart", "prompt": "UserPromptSubmit", "pre": "PreToolUse", "post": "PostToolUse", "compact": "PostCompact", "stop": "Stop"}[*event]
	}
	if *event == "stop" {
		hostEvent = "Stop" // the reply form is fixed by our event, not the payload's spelling
	}
	ctx, userMsg := HookReplyFull(*event, in)
	wrote = true
	base.WriteHookOutput(os.Stdout, base.Host(), hostEvent, ctx, userMsg)
	return nil
}

func runMCP(args []string) error {
	tools := []base.Tool{
		{Name: "ortg_overview", Description: toolDescription("ortg_overview"),
			Props: map[string]base.Prop{"module": {Type: "string", Description: "只看这个模块(纲要行 B 标签)；\"*\" 取全部；留空按整份预算给整份或模块清单"},
				"force": {Type: "boolean", Description: "本会话已发过的条目也重发；只在上下文里确实看不到它们时用"},
				"rules": {Type: "string", Description: rulesArgumentDescription},
				"init":  {Type: "boolean", Description: "仓库还没有 ortg.tsv 时建表；只在用户明确要求创建（初始化）或对齐纲要时传 true"}},
			// Claude Code saves an MCP result above 50000 chars to a file and
			// shows the model a 2KB preview unless the tool declares a larger
			// threshold here (its ceiling is 500000); Codex keeps a result
			// up to tool_output_token_limit from its config.toml instead.
			Meta: map[string]any{"anthropic/maxResultSizeChars": claudeLimits.max},
			Handler: func(a base.Args) (string, error) {
				m, _ := a.String("module")
				f, err := a.Bool("force")
				if err != nil {
					return "", err
				}
				if _, present := a["rules"]; present {
					cursor, ok := a["rules"].(string)
					if !ok {
						return "", fmt.Errorf("%s", rulesBadType)
					}
					_, module := a["module"]
					_, init := a["init"]
					if module || init {
						return "", fmt.Errorf("%s", rulesMixedArgs)
					}
					return RulesTool(cursor, f)
				}
				init, err := a.Bool("init")
				if err != nil {
					return "", err
				}
				return OverviewTool(m, f, init)
			}},
		// Called by the PreToolUse hook (type mcp_tool in hooks/hooks.json),
		// never by the model: the host fills the arguments from the hook input,
		// a field the call lacks arriving as "".
		{Name: "ortg_gate", Hidden: true,
			Props: map[string]base.Prop{"tool": {Type: "string"}, "path": {Type: "string"}, "dir": {Type: "string"},
				"command": {Type: "string"}, "agent": {Type: "string"}, "use": {Type: "string"}},
			Handler: func(a base.Args) (string, error) {
				tool, _ := a.String("tool")
				p, _ := a.String("path")
				dir, _ := a.String("dir")
				cmd, _ := a.String("command")
				agent, _ := a.String("agent")
				use, _ := a.String("use")
				return gateHook(tool, p, dir, cmd, agent, use)
			}},
		{Name: "ortg_review", Description: toolDescription("ortg_review"),
			Props: map[string]base.Prop{"rulings": {Type: "array", Description: "对上一次核对给了正文的每条契约写一行「契约键：裁决」（需求是否讲到这个场景、与守护测试一致还是相反、按哪条证据裁决）；缺了裁决计划不收敛"},
				"final":      {Type: "boolean", Description: finalFlagDescription},
				"generation": {Type: "string", Description: finalGenerationDescription},
				"report":     {Type: "array", Description: finalReportDescription},
				"requirements": {Type: "array", Description: finalRequirementsDescription, Items: map[string]any{
					"type": "object", "additionalProperties": false,
					"required": []string{"requirement", "status", "assertion"},
					"properties": map[string]any{
						"requirement": map[string]any{"type": "string"},
						"status":      map[string]any{"type": "string", "enum": []string{"supported", "failed", "blocked", "unverified"}},
						"assertion":   map[string]any{"type": "string"},
						"evidence":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					}}}},
			Handler: func(a base.Args) (string, error) {
				f, err := a.Bool("final")
				if err != nil {
					return "", err
				}
				if f {
					g, err := a.String("generation")
					if err != nil {
						return "", err
					}
					report, err := a.Strings("report")
					if err != nil {
						return "", err
					}
					if requirements, present := a["requirements"]; present {
						if _, mixed := a["report"]; mixed {
							return "", fmt.Errorf("%s", finalRequirementsBad)
						}
						return finalRequirements(g, report, requirements)
					}
					return finalReview(g, report)
				}
				rs, err := a.Strings("rulings")
				if err != nil {
					return "", err
				}
				return Review(rs...)
			}},
		{Name: "ortg_status", Description: toolDescription("ortg_status"),
			Props:   map[string]base.Prop{},
			Handler: func(a base.Args) (string, error) { return StatusTool() }},
		{Name: "ortg_update", Description: toolDescription("ortg_update"),
			Props: map[string]base.Prop{"path": {Type: "string", Description: "仓库相对路径"}, "outline": {Type: "string", Description: "完整纲要行"},
				"items": {Type: "array", Description: updateItemsDescription}},
			Handler: func(a base.Args) (string, error) {
				if _, ok := a["items"]; ok {
					items, err := a.Strings("items")
					if err != nil {
						return "", err
					}
					return UpdateItems(items)
				}
				p, err := a.String("path")
				if err != nil {
					return "", err
				}
				l, err := a.String("outline")
				if err != nil {
					return "", err
				}
				return Update(p, l)
			}},
		{Name: "ortg_target", Description: toolDescription("ortg_target"),
			Props: map[string]base.Prop{"path": {Type: "string", Description: "仓库相对路径"}, "outline": {Type: "string", Description: "目标纲要行；只改实现、改完纲要不变时传 = (等于现在的纲要)"},
				"delete": {Type: "boolean", Description: "标记计划删除"}, "document": {Type: "string", Description: "整份纲要文档文本"},
				"items": {Type: "array", Description: "一次写多个文件：每项 \"路径 目标纲要行\"，纲要行写 = 表示纲要不变，写 删除 表示计划删除；给了 items 就不看 path/outline/delete"}},
			Handler: func(a base.Args) (string, error) {
				items, err := a.Strings("items")
				if err != nil {
					return "", err
				}
				if len(items) > 0 {
					return TargetItems(items)
				}
				p, _ := a.String("path")
				l, _ := a.String("outline")
				d, err := a.Bool("delete")
				if err != nil {
					return "", err
				}
				doc, _ := a.String("document")
				return Target(p, l, d, doc)
			}},
		{Name: "ortg_align", Description: toolDescription("ortg_align"),
			Props:    map[string]base.Prop{"mode": {Type: "string", Description: "all 或 paths", Enum: []string{"all", "paths"}}, "paths": {Type: "array", Description: "mode=paths 时的路径列表"}},
			Required: []string{"mode"},
			Handler: func(a base.Args) (string, error) {
				m, _ := a.String("mode")
				ps, err := a.Strings("paths")
				if err != nil {
					return "", err
				}
				return Align(m, ps)
			}},
		{Name: "ortg_header", Description: toolDescription("ortg_header"),
			Props: map[string]base.Prop{"header": {Type: "string", Description: "整块纲要头，每行以#开头"}, "ignore_dirs": {Type: "array", Description: "忽略目录"},
				"mode":         {Type: "string", Description: "build 全库初始化；task 部分纲要下任务维护；空串恢复旧兼容行为；不传保持当前模式", Enum: []string{"build", "task", ""}},
				"language":     {Type: "string", Description: headerLanguageDescription, Enum: []string{"zh", "en"}},
				"ignore_files": {Type: "array", Description: "忽略文件或glob"},
				"keep_files":   {Type: "array", Description: "白名单，压过忽略规则的文件或glob"},
				"observe_dirs": {Type: "array", Description: "观察目录：记指纹报变动，不要求纲要"}, "observe_files": {Type: "array", Description: "观察文件或glob：记指纹报变动，不要求纲要"},
				"dirs": {Type: "array", Description: "目录标题，形如 目录=标题"}},
			Handler: func(a base.Args) (string, error) {
				h, _ := a.String("header")
				var language *string
				if value, exists := a["language"]; exists {
					selected, ok := value.(string)
					if !ok {
						return "", fmt.Errorf("%s", userText(currentUserLanguage(),
							"language 只接受 zh 或 en，配置未写入。",
							"language must be zh or en; the configuration was not changed.",
						))
					}
					language = &selected
				}
				var modes []string
				if value, exists := a["mode"]; exists {
					mode, ok := value.(string)
					if !ok {
						return "", fmt.Errorf("%s", userText(currentUserLanguage(),
							"mode 只接受 build、task 或空串（恢复旧兼容行为），配置未写入",
							"mode must be build, task or an empty string; the configuration was not changed",
						))
					}
					modes = []string{mode}
				}
				id, err := a.Strings("ignore_dirs")
				if err != nil {
					return "", err
				}
				ifl, err := a.Strings("ignore_files")
				if err != nil {
					return "", err
				}
				kf, err := a.Strings("keep_files")
				if err != nil {
					return "", err
				}
				od, err := a.Strings("observe_dirs")
				if err != nil {
					return "", err
				}
				of, err := a.Strings("observe_files")
				if err != nil {
					return "", err
				}
				ds, err := a.Strings("dirs")
				if err != nil {
					return "", err
				}
				return headerConfig(h, id, ifl, kf, od, of, ds, modes, language, false)
			}},
	}
	// Every call first says whose it is: what was sent, and the gate's
	// state, are kept per session.
	for i := range tools {
		h := tools[i].Handler
		tools[i].Handler = func(a base.Args) (string, error) {
			useCallSession(a)
			return h(a)
		}
	}
	if Disabled("") {
		// ortg.disable: the model gets one line and no tools. Exiting instead
		// would make Claude Code cache the failure and skip this server for
		// 15 minutes in every repository. The hidden gate stays so the
		// host's gate hook gets its (always allowing) answer.
		var gate []base.Tool
		for _, t := range tools {
			if t.Hidden {
				gate = append(gate, t)
			}
		}
		return base.Serve(os.Stdin, os.Stdout, "ortg", version, gate, disabledReply)
	}
	return base.Serve(os.Stdin, os.Stdout, "ortg", version, tools)
}
