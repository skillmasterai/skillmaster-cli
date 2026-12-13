package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/skillmasterai/skillmaster-cli/internal/config"
	"github.com/skillmasterai/skillmaster-cli/internal/rule"
)

// `self` — what this CLI manages about itself: its binary, its diagnosis, and the rule it carries.
//
// **Grouping is the decision, not the names** (ADR 0248): `update`, `doctor` and the rule used to be
// three separate top-level doors, and nothing said they were one thing.
func selfCmd(ctx context.Context, args []string) (err error) {
	if len(args) == 0 {
		return usagef("%s", usageAt("self"))
	}
	defer func() { err = retargetUsage(err, "self "+args[0]) }()
	switch args[0] {
	case "update":
		return updateCmd(ctx, args[1:])
	case "doctor":
		return doctorCmd(ctx, args[1:])
	case "rule":
		return selfRule(args[1:])
	default:
		return unknownName("self", args[0], childNames("self"))
	}
}

// selfRule is the rule's three verbs. **It only reads** (ADR 0249): the file belongs to the agent,
// and the CLI writes neither it nor a record of it.
func selfRule(args []string) (err error) {
	if len(args) == 0 {
		return usagef("%s", usageAt("self rule"))
	}
	defer func() { err = retargetUsage(err, "self rule "+args[0]) }()
	switch args[0] {
	case "print":
		if len(args) > 1 {
			return unknownFlag("self rule print", args[1])
		}
		os.Stdout.Write(rule.Block())
		return nil
	case "check":
		path := ""
		remember := false
		for _, arg := range args[1:] {
			switch {
			case arg == "--remember":
				remember = true
			// **A flag is not a file name.** `self rule check --not-a-flag` would otherwise answer
			// 「没有」 about a path that never existed, which reads as a fact instead of a typo.
			case strings.HasPrefix(arg, "-"):
				return unknownFlag("self rule check", arg)
			case path == "":
				path = arg
			default:
				return usagef("%s", usageAt("self rule check"))
			}
		}
		if path == "" {
			return usagef("%s", usageAt("self rule check"))
		}
		return ruleCheck(path, remember)
	case "decline":
		undo := false
		for _, arg := range args[1:] {
			if arg != "--undo" {
				return unknownFlag("self rule decline", arg)
			}
			undo = true
		}
		return ruleDecline(undo)
	default:
		return unknownName("self rule", args[0], childNames("self rule"))
	}
}

// ruleCheckWords are the words v94's `install --check` used, kept because agents and docs already
// speak them (ADR 0249).
var ruleCheckWords = map[string]string{
	"legacy":    "旧版",
	"modified":  "无法判断",
	"ignored":   "读不到",
	"absent":    "没有",
	"unmanaged": "不管",
}

// ruleCheck answers one file's state and, for an old one, the lines that are missing.
//
// **Exit 0 means "the editor reads the current rule"; every other answer is 1**, which is what lets
// an agent run it as a check. A usage error stays 2 through the caller.
//
// **The changes are stdout, not a version note on stderr.** The agent needs the list to act; putting
// it on the diagnostic stream is how 1.10.2's notice ended up inside a user's memory file.
func ruleCheck(path string, remember bool) error {
	result := rule.CheckFile(path)
	shown := path
	if abs, err := rule.ExpandPath(path); err == nil {
		shown = abs
	}
	switch {
	case result.State == "present":
		line := "当前  " + shown
		switch {
		case result.Detail != "":
			line += "（" + result.Detail + "）"
		case len(result.Missing) > 0:
			// **A missing line is named, not hidden.** It may be the person's edit (and
			// `--remember` still records), or a torn write; either way the agent should see it.
			line += "（缺 1 行：" + result.Missing[0] + "；可能是你删掉的）"
		}
		fmt.Println(line)
	case result.State == "legacy" && result.BaseVersion > 0:
		fmt.Printf("第 %d 版  %s\n", result.BaseVersion, shown)
		for _, change := range result.Changes {
			fmt.Println("  " + formatChange(change))
		}
	default:
		word := ruleCheckWords[result.State]
		if word == "" {
			word = result.State
		}
		if result.Detail != "" {
			fmt.Printf("%s  %s（%s）\n", word, shown, result.Detail)
		} else {
			fmt.Printf("%s  %s\n", word, shown)
		}
	}
	if remember {
		return rememberRule(result)
	}
	if result.State == "present" {
		return nil
	}
	return &exitError{code: 1}
}

// formatChange is what the agent reads for one line: add it, replace the old one, or leave it alone.
func formatChange(change rule.Change) string {
	switch change.Kind {
	case "added":
		return "新增：" + change.New
	case "modified":
		return fmt.Sprintf("修改：%s → %s", change.Old, change.New)
	case "skipped":
		return "跳过：" + change.New + "（这一行找不到，可能被改过）"
	default:
		return change.New
	}
}

// rememberRule records the agent's report, but only when there is nothing left to write.
//
// **A refused `--remember` is the point of the command.** It would be easy to record the version and
// go quiet; that is exactly the old bug, in a new place. The file is current, or the only changes
// left are lines the person edited; anything else means the update has not happened.
func rememberRule(result rule.CheckResult) error {
	// **A current block with an old copy beside it is not finished.** The editor reads two rule
	// sets; the install docs already say to delete the leftover first.
	if result.State == "present" && result.Detail != "" {
		fmt.Println("文件里旁边还有一段旧守则，先删掉再 --remember。")
		return &exitError{code: 1}
	}
	unapplied := 0
	for _, change := range result.Changes {
		if change.Kind != "skipped" {
			unapplied++
		}
	}
	// **A pre-v2 one-liner is not a versioned paragraph.** There is no diff to have applied; it has
	// to be rewritten from `self rule print`, so `--remember` must not silence it.
	if result.State != "present" && (result.State != "legacy" || result.BaseVersion == 0 || unapplied > 0) {
		if unapplied > 0 {
			fmt.Printf("还有 %d 行没更新，先改完再 --remember。\n", unapplied)
		} else {
			fmt.Println("这个文件还没到可记录的状态；先按上面的说明处理。")
		}
		return &exitError{code: 1}
	}
	dir, err := config.Dir()
	if err != nil {
		return fmt.Errorf("找不到用户配置目录：%w", err)
	}
	if err := rule.MarkApplied(dir, rule.Version); err != nil {
		return fmt.Errorf("记录守则版本：%w", err)
	}
	if result.State == "present" {
		fmt.Printf("已记下：第 %d 版已应用。\n", rule.Version)
		return nil
	}
	fmt.Printf("已记下：剩下的都是你改过的行，第 %d 版视为已应用。\n", rule.Version)
	return nil
}

// ruleDecline records the person's answer for this rule version and nothing else.
func ruleDecline(undo bool) error {
	dir, err := config.Dir()
	if err != nil {
		return fmt.Errorf("找不到用户配置目录：%w", err)
	}
	if undo {
		if err := rule.ClearDeclined(dir); err != nil {
			return err
		}
		fmt.Println("已恢复：下次命令会重新提示。")
		return nil
	}
	if err := rule.SetDeclined(dir, rule.Version); err != nil {
		return err
	}
	fmt.Printf("已记下：不再提示第 %d 版的守则更新；第 %d 版仍会提示一次。\n", rule.Version, rule.Version+1)
	return nil
}

// installedRuleLine is startup's local answer to "which agents already carry the rule?".
//
// **It reads the files, not a record.** A record outlives its file; the line is printed right above
// the instructions for writing the rule, so it has to describe the disk.
func installedRuleLine() (string, bool) {
	dir, err := config.Dir()
	if err != nil {
		return "", false
	}
	st, _, err := rule.LoadLocalState(dir)
	if err != nil || st.DeclinedVersion >= rule.Version {
		return "", false
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", false
	}
	labels := make([]string, 0, 4)
	for _, detection := range rule.Detect(home) {
		if detection.Present {
			labels = append(labels, detection.Agent)
		}
	}
	if len(labels) == 0 {
		return "", false
	}
	return "已经写入守则的 Agent：" + strings.Join(labels, "、") + "。检查：skmr self rule check <路径>", true
}
