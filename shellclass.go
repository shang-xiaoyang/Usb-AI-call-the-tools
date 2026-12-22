package main

import (
	"path/filepath"
	"regexp"
	"strings"
)

// ShellRisk 是一条 shell 命令的风险分级结果。
// readonly: 可证明只读（自动模式下可自动执行）
// mutating: 可能修改系统（自动/询问模式需要用户确认）
// catastrophic: 灾难性命令（任何模式都强制拦截）
type ShellRisk struct {
	Level  string
	Reason string
}

var (
	forkBombRe = regexp.MustCompile(`:\s*\(\s*\)\s*\{[^}]*:\s*\|\s*:[^}]*&[^}]*\}`)
	fdDupRe    = regexp.MustCompile(`\d*>&\d+`)
	diskDevRe  = regexp.MustCompile(`^/dev/(sd|hd|vd|xvd|nvme|mmcblk|md|dm-|loop|disk)[a-z0-9]*`)
	curlFlagRe = regexp.MustCompile(`^-[a-zA-Z]+$`)
)

var systemDirs = []string{
	"/", "/etc", "/usr", "/var", "/boot", "/bin", "/sbin", "/lib", "/lib64",
	"/opt", "/root", "/home", "/dev", "/proc", "/sys", "/srv", "/mnt", "/media",
}

type shTok struct {
	val string
	op  bool
}

type shFlags struct {
	hasSubst    bool
	hasGroup    bool
	hasBg       bool
	hasBadQuote bool
}

type parsedCmd struct {
	words     []string
	redirects []redir
}

type redir struct {
	op     string
	target string
}

// ---------------------------------------------------------------------------
// 分词
// ---------------------------------------------------------------------------

func shellTokenize(s string) ([]shTok, shFlags) {
	var flags shFlags
	var toks []shTok
	var cur strings.Builder
	hasWord := false
	flush := func() {
		if hasWord {
			toks = append(toks, shTok{val: cur.String()})
			cur.Reset()
			hasWord = false
		}
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch c {
		case ' ', '\t', '\r':
			flush()
		case '\n':
			flush()
			toks = append(toks, shTok{val: ";", op: true})
		case ';':
			flush()
			toks = append(toks, shTok{val: ";", op: true})
		case '|':
			flush()
			if i+1 < len(rs) && rs[i+1] == '|' {
				toks = append(toks, shTok{val: "||", op: true})
				i++
			} else {
				toks = append(toks, shTok{val: "|", op: true})
			}
		case '&':
			flush()
			if i+1 < len(rs) && rs[i+1] == '&' {
				toks = append(toks, shTok{val: "&&", op: true})
				i++
			} else {
				flags.hasBg = true
				toks = append(toks, shTok{val: "&", op: true})
			}
		case '>':
			flush()
			if i+1 < len(rs) && rs[i+1] == '>' {
				toks = append(toks, shTok{val: ">>", op: true})
				i++
			} else {
				toks = append(toks, shTok{val: ">", op: true})
			}
		case '<':
			flush()
			toks = append(toks, shTok{val: "<", op: true})
		case '(', ')':
			flush()
			flags.hasGroup = true
			toks = append(toks, shTok{val: string(c), op: true})
		case '\'':
			hasWord = true
			j := i + 1
			for j < len(rs) && rs[j] != '\'' {
				cur.WriteRune(rs[j])
				j++
			}
			if j >= len(rs) {
				flags.hasBadQuote = true
			}
			i = j
		case '"':
			hasWord = true
			j := i + 1
			closed := false
			for j < len(rs) {
				ch := rs[j]
				if ch == '\\' && j+1 < len(rs) {
					next := rs[j+1]
					if next == '"' || next == '\\' || next == '$' || next == '`' {
						cur.WriteRune(next)
						j += 2
						continue
					}
					if next == '\n' {
						j += 2
						continue
					}
				}
				if ch == '"' {
					closed = true
					break
				}
				cur.WriteRune(ch)
				j++
			}
			if !closed {
				flags.hasBadQuote = true
			}
			i = j
		case '\\':
			if i+1 < len(rs) {
				if rs[i+1] == '\n' {
					i++
					continue
				}
				cur.WriteRune(rs[i+1])
				hasWord = true
				i++
			}
		case '$':
			hasWord = true
			if i+1 < len(rs) && rs[i+1] == '(' {
				flags.hasSubst = true
			}
			cur.WriteRune(c)
		case '`':
			flags.hasSubst = true
			cur.WriteRune(c)
			hasWord = true
		default:
			cur.WriteRune(c)
			hasWord = true
		}
	}
	flush()
	return toks, flags
}

// extractSubstitutions 提取命令替换（$(...) 与反引号）中的内容，用于递归做灾难性检查。
func extractSubstitutions(s string) []string {
	var subs []string
	inSingle, inDouble := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' && !inSingle {
			i++
			continue
		}
		if c == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if c == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if !inSingle && c == '$' && i+1 < len(s) && s[i+1] == '(' {
			depth := 0
			start := i + 2
			j := start
			sq, dq := false, false
			for ; j < len(s); j++ {
				ch := s[j]
				if ch == '\\' && !sq {
					j++
					continue
				}
				if ch == '\'' && !dq {
					sq = !sq
					continue
				}
				if ch == '"' && !sq {
					dq = !dq
					continue
				}
				if sq || dq {
					continue
				}
				if ch == '(' {
					depth++
				} else if ch == ')' {
					if depth == 0 {
						break
					}
					depth--
				}
			}
			if j > start {
				subs = append(subs, s[start:j])
			}
			if j < len(s) {
				i = j
			}
			continue
		}
		if !inSingle && c == '`' {
			j := i + 1
			for j < len(s) && s[j] != '`' {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			if j > i+1 {
				subs = append(subs, s[i+1:j])
			}
			if j < len(s) {
				i = j
			}
			continue
		}
	}
	return subs
}

func parseCommands(toks []shTok) []parsedCmd {
	var cmds []parsedCmd
	var cur parsedCmd
	hasWords := false
	flush := func() {
		if hasWords || len(cur.redirects) > 0 {
			cmds = append(cmds, cur)
		}
		cur = parsedCmd{}
		hasWords = false
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if !t.op {
			if t.val != "" {
				cur.words = append(cur.words, t.val)
				hasWords = true
			}
			continue
		}
		switch t.val {
		case ">", ">>", "<":
			target := ""
			if i+1 < len(toks) && !toks[i+1].op {
				target = toks[i+1].val
				i++
			}
			cur.redirects = append(cur.redirects, redir{op: t.val, target: target})
		default: // ; && || | & ( )
			flush()
		}
	}
	flush()
	return cmds
}

// ---------------------------------------------------------------------------
// 风险分级入口
// ---------------------------------------------------------------------------

func classifyShell(command string) ShellRisk {
	raw := strings.TrimSpace(command)
	if raw == "" {
		return ShellRisk{Level: "mutating", Reason: "空命令"}
	}
	if forkBombRe.MatchString(raw) {
		return ShellRisk{Level: "catastrophic", Reason: "疑似 fork 炸弹"}
	}
	// 先递归检查命令替换中的内容，防止 echo $(rm -rf /) 之类的隐藏命令
	for _, sub := range extractSubstitutions(raw) {
		if r := classifyShell(sub); r.Level == "catastrophic" {
			return r
		}
	}

	tokSrc := fdDupRe.ReplaceAllString(raw, " ")
	toks, flags := shellTokenize(tokSrc)
	cmds := parseCommands(toks)
	if len(cmds) == 0 {
		return ShellRisk{Level: "mutating", Reason: "无法解析命令"}
	}

	for _, c := range cmds {
		if r, bad := inspectCatastrophic(c); bad {
			return ShellRisk{Level: "catastrophic", Reason: r}
		}
	}

	if flags.hasSubst || flags.hasGroup || flags.hasBg || flags.hasBadQuote {
		return ShellRisk{Level: "mutating"}
	}

	allReadonly := true
	for _, c := range cmds {
		if !isReadonlyParsedCmd(c) {
			allReadonly = false
			break
		}
	}
	if allReadonly {
		return ShellRisk{Level: "readonly"}
	}
	return ShellRisk{Level: "mutating"}
}

// ---------------------------------------------------------------------------
// 灾难性命令检查
// ---------------------------------------------------------------------------

func inspectCatastrophic(c parsedCmd) (string, bool) {
	for _, r := range c.redirects {
		if r.op == ">" || r.op == ">>" {
			if diskDevRe.MatchString(r.target) {
				return "重定向写入磁盘设备 " + r.target, true
			}
		}
	}
	name, args, _, bare := unwrapWords(c.words)
	if bare || name == "" {
		return "", false
	}
	if name == "mkfs" || strings.HasPrefix(name, "mkfs.") {
		return "磁盘格式化/擦除命令 " + name, true
	}
	switch name {
	case "bash", "sh", "dash", "zsh", "ksh", "fish":
		for i, a := range args {
			isCmd := a == "-c" || a == "--command"
			if !isCmd && strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a[1:], "c") {
				isCmd = true
			}
			if isCmd && i+1 < len(args) {
				if r := classifyShell(args[i+1]); r.Level == "catastrophic" {
					return r.Reason, true
				}
			}
		}
	case "su":
		for i, a := range args {
			if (a == "-c" || a == "--command") && i+1 < len(args) {
				if r := classifyShell(args[i+1]); r.Level == "catastrophic" {
					return r.Reason, true
				}
			}
		}
	case "eval":
		if r := classifyShell(strings.Join(args, " ")); r.Level == "catastrophic" {
			return r.Reason, true
		}
	case "mkswap", "wipefs", "blkdiscard":
		return "磁盘格式化/擦除命令 " + name, true
	case "dd":
		for _, a := range args {
			if strings.HasPrefix(a, "of=/dev/") {
				dev := strings.TrimPrefix(a, "of=")
				if dev != "/dev/null" && dev != "/dev/zero" && dev != "/dev/full" && dev != "/dev/random" && dev != "/dev/urandom" && dev != "/dev/stdout" && dev != "/dev/stderr" && dev != "/dev/tty" {
					return "dd 直接写入设备 " + dev, true
				}
			}
		}
	case "cp", "tee", "cat":
		for _, a := range args {
			if diskDevRe.MatchString(a) {
				return name + " 直接写入磁盘设备 " + a, true
			}
		}
	case "fdisk", "sfdisk", "gdisk", "sgdisk", "parted":
		if !partitionListOnly(name, args) {
			return "分区工具 " + name + " 可能改写分区表", true
		}
	case "rm":
		recursive := false
		var targets []string
		for _, a := range args {
			if a == "--no-preserve-root" {
				return "rm --no-preserve-root 删除根目录", true
			}
			if a == "--recursive" {
				recursive = true
				continue
			}
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && len(a) > 1 {
				if strings.ContainsAny(a[1:], "rR") {
					recursive = true
				}
				continue
			}
			if strings.HasPrefix(a, "--") {
				continue
			}
			targets = append(targets, a)
		}
		if recursive {
			for _, t := range targets {
				if isRootOrSystemTarget(t) {
					return "递归删除系统关键目录 " + t, true
				}
			}
		}
	case "chmod", "chown":
		recursive := false
		var targets []string
		for _, a := range args {
			if a == "--recursive" {
				recursive = true
				continue
			}
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && len(a) > 1 {
				if strings.ContainsAny(a[1:], "rR") {
					recursive = true
				}
				continue
			}
			if strings.HasPrefix(a, "--") {
				continue
			}
			targets = append(targets, a)
		}
		if recursive && len(targets) > 0 {
			// chown 的第一个位置参数可能是 user:group，最后一个才是目标路径
			for _, t := range targets {
				if isRootOrSystemTarget(t) {
					return "递归修改系统关键目录权限 " + t, true
				}
			}
		}
	case "mv":
		for _, a := range args {
			if strings.HasPrefix(a, "-") {
				continue
			}
			if isRootOrSystemTarget(a) {
				return "移动系统关键目录 " + a, true
			}
		}
	}
	return "", false
}

func partitionListOnly(name string, args []string) bool {
	hasList := false
	for _, a := range args {
		switch a {
		case "-l", "--list", "-s", "--show-size", "-d", "--dump", "-p", "--print", "print":
			hasList = true
		}
	}
	if !hasList {
		return false
	}
	switch name {
	case "fdisk", "gdisk":
		return true
	case "sfdisk":
		return true
	case "sgdisk":
		return true
	case "parted":
		for _, a := range args {
			switch a {
			case "mklabel", "mkpart", "rm", "resizepart", "set", "mkfs", "toggle", "name", "rescue", "disk_set", "disk_toggle":
				return false
			}
		}
		return true
	}
	return false
}

// isRootOrSystemTarget 判断路径是否为根目录或系统关键目录本身（含 /* 通配）。
func isRootOrSystemTarget(target string) bool {
	t := strings.TrimSpace(target)
	if t == "" {
		return false
	}
	if t == "~" || t == "~/" || t == "$HOME" || t == "${HOME}" || t == "$HOME/" || t == "${HOME}/" || t == "$HOME/*" || t == "${HOME}/*" {
		return true
	}
	// 去掉尾部的 /*、*、/ 等
	base := t
	base = strings.TrimSuffix(base, "*")
	base = strings.TrimRight(base, "/")
	if base == "" {
		// 原始值是 "/" 或 "/*"
		return strings.HasPrefix(t, "/")
	}
	for _, d := range systemDirs {
		if d == "/" {
			continue
		}
		if base == d {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// 只读命令判定
// ---------------------------------------------------------------------------

func isEnvAssignment(w string) bool {
	eq := strings.IndexByte(w, '=')
	if eq <= 0 {
		return false
	}
	name := w[:eq]
	for i, r := range name {
		if r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (i > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}

// unwrapWords 跳过环境变量赋值、sudo/env/timeout/nice 前缀，返回实际命令名与参数。
// wrapper 为 true 表示使用了 sudo/doas/env 等提权/改环境包装（只读判定会拒绝）。
func unwrapWords(words []string) (name string, args []string, wrapper bool, bare bool) {
	ws := words
	for len(ws) > 0 {
		w := ws[0]
		if isEnvAssignment(w) {
			ws = ws[1:]
			continue
		}
		base := filepath.Base(w)
		switch base {
		case "sudo", "doas":
			wrapper = true
			ws = ws[1:]
			for len(ws) > 0 {
				a := ws[0]
				if a == "--" {
					ws = ws[1:]
					break
				}
				if !strings.HasPrefix(a, "-") {
					break
				}
				ws = ws[1:]
				switch a {
				case "-u", "-g", "-U", "-C", "-p", "-h", "-r", "-t", "-T", "--user", "--group", "--host", "--prompt":
					if len(ws) > 0 {
						ws = ws[1:]
					}
				}
			}
			continue
		case "env":
			wrapper = true
			ws = ws[1:]
			for len(ws) > 0 {
				a := ws[0]
				if a == "--" {
					ws = ws[1:]
					break
				}
				if !strings.HasPrefix(a, "-") {
					break
				}
				ws = ws[1:]
				switch a {
				case "-u", "--unset", "-C", "--chdir", "-S", "--split-string":
					if len(ws) > 0 {
						ws = ws[1:]
					}
				}
			}
			continue
		case "timeout":
			ws = ws[1:]
			for len(ws) > 0 {
				a := ws[0]
				if a == "--" {
					ws = ws[1:]
					break
				}
				if !strings.HasPrefix(a, "-") {
					break
				}
				ws = ws[1:]
				switch a {
				case "-s", "-k", "--signal", "--kill-after":
					if len(ws) > 0 {
						ws = ws[1:]
					}
				}
			}
			if len(ws) > 0 {
				ws = ws[1:] // duration
			}
			continue
		case "nice":
			ws = ws[1:]
			for len(ws) > 0 && strings.HasPrefix(ws[0], "-") {
				a := ws[0]
				ws = ws[1:]
				if a == "-n" || a == "--adjustment" {
					if len(ws) > 0 {
						ws = ws[1:]
					}
				}
			}
			continue
		}
		break
	}
	if len(ws) == 0 {
		return "", nil, wrapper, true
	}
	return filepath.Base(ws[0]), ws[1:], wrapper, false
}

func isReadonlyParsedCmd(c parsedCmd) bool {
	// 只允许重定向到 /dev/null
	for _, r := range c.redirects {
		if r.target != "/dev/null" {
			return false
		}
	}
	if len(c.words) == 0 {
		return len(c.redirects) == 0
	}
	name, args, wrapper, bare := unwrapWords(c.words)
	if wrapper || bare || name == "" {
		return false
	}
	return isReadonlyCommand(name, args)
}

func hasArgFold(args []string, want ...string) bool {
	for _, a := range args {
		for _, w := range want {
			if a == w {
				return true
			}
		}
	}
	return false
}

func anyArgPrefix(args []string, prefixes ...string) bool {
	for _, a := range args {
		for _, p := range prefixes {
			if strings.HasPrefix(a, p) {
				return true
			}
		}
	}
	return false
}

func anyArgContains(args []string, subs ...string) bool {
	for _, a := range args {
		for _, s := range subs {
			if strings.Contains(a, s) {
				return true
			}
		}
	}
	return false
}

func countPositional(args []string) int {
	n := 0
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			n++
		}
	}
	return n
}

func firstPositional(args []string) string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return ""
}

func isReadonlyCommand(name string, args []string) bool {
	switch name {
	case "ls", "pwd", "cat", "head", "tail", "grep", "egrep", "fgrep", "zgrep", "zcat", "bzcat", "xzcat",
		"tac", "rev", "nl", "stat", "file", "wc", "du", "df", "free", "uptime", "uname",
		"whoami", "id", "w", "who", "last", "lastb", "lscpu", "lsmod", "lsblk", "blkid",
		"lsusb", "lspci", "findmnt", "pstree", "pgrep", "pidof", "ps", "strings", "od",
		"hexdump", "comm", "cmp", "diff", "cut", "tr", "column", "realpath", "readlink",
		"dirname", "basename", "md5sum", "sha1sum", "sha256sum", "sha512sum", "b2sum",
		"cksum", "sum", "arch", "nproc", "lsns", "lsipc", "lslogins", "lsattr", "getfacl",
		"printenv", "echo", "printf", "true", "false", "test", "[", "jq", "getent",
		"hostid", "groups", "users", "tty", "vmstat", "mpstat", "pidstat", "sensors",
		"iostat", "dpkg-query":
		return true
	case "env":
		return len(args) == 0
	case "command":
		return len(args) > 0 && (args[0] == "-v" || args[0] == "-V")
	case "uniq", "xxd", "base64":
		// 这些命令的第二个位置参数会被当作输出文件
		return countPositional(args) <= 1
	case "sort":
		if hasArgFold(args, "-o", "--output") || anyArgPrefix(args, "--output=") {
			return false
		}
		return true
	case "top":
		batch, finite := false, false
		for i, a := range args {
			if a == "-b" {
				batch = true
			} else if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && len(a) > 1 {
				if strings.ContainsRune(a[1:], 'b') {
					batch = true
				}
				if strings.ContainsRune(a[1:], 'n') && len(a) > 2 && a[2] >= '0' && a[2] <= '9' {
					finite = true
				}
			}
			if a == "-n" {
				if i+1 < len(args) {
					finite = true
				}
			}
		}
		return batch && finite
	case "find":
		return !anyArgPrefix(args, "-delete", "-exec", "-execdir", "-ok", "-okdir", "-fprint", "-fls")
	case "tree":
		return !hasArgFold(args, "-o") && !anyArgPrefix(args, "--output")
	case "hostname":
		return firstPositional(args) == ""
	case "date":
		return !hasArgFold(args, "-s", "--set") && !anyArgPrefix(args, "--set=")
	case "mount":
		return len(args) == 0 || (len(args) == 1 && args[0] == "-l")
	case "hostnamectl":
		if len(args) == 0 {
			return true
		}
		if len(args) == 1 && (args[0] == "hostname" || args[0] == "--static" || args[0] == "--transient" || args[0] == "--pretty") {
			return true
		}
		fp := firstPositional(args)
		return fp == "" || fp == "status" || fp == "show"
	case "timedatectl":
		if anyArgContains(args, "set-", "set-timezone", "set-local-rtc", "set-ntp") {
			return false
		}
		fp := firstPositional(args)
		return fp == "" || fp == "status" || fp == "show" || fp == "list-timezones" || fp == "timesync-status" || fp == "show-timesync"
	case "localectl":
		fp := firstPositional(args)
		return fp == "" || fp == "status" || fp == "show" || strings.HasPrefix(fp, "list-")
	case "loginctl":
		if anyArgContains(args, "kill-", "terminate-", "lock-", "unlock-", "enable-linger", "disable-linger", "set-", "attach", "flush", "clear") {
			return false
		}
		fp := firstPositional(args)
		return fp == "" || strings.HasPrefix(fp, "list-") || strings.HasPrefix(fp, "show-") || strings.HasPrefix(fp, "session-") || strings.HasPrefix(fp, "user-") || fp == "show"
	case "systemctl":
		allowed := map[string]bool{
			"status": true, "is-active": true, "is-enabled": true, "is-failed": true,
			"is-system-running": true, "list-units": true, "list-unit-files": true,
			"list-dependencies": true, "list-jobs": true, "list-timers": true,
			"list-sockets": true, "list-machines": true, "show": true, "cat": true,
			"show-environment": true, "get-default": true, "help": true,
		}
		fp := firstPositional(args)
		if fp == "" {
			// 仅带 --failed / --version 等选项时也是只读列表（停止等动作都需要动词参数）
			return true
		}
		return allowed[fp]
	case "journalctl":
		if hasArgFold(args, "-f", "--follow", "--rotate", "--flush", "--sync", "--update-catalog", "--setup-keys", "--relinquish-var", "--smart-relinquish-var") {
			return false
		}
		return !anyArgPrefix(args, "--vacuum", "--relinquish", "--setup-keys")
	case "dmesg":
		if hasArgFold(args, "-c", "-C", "-n", "-w", "-W", "--clear", "--read-clear", "--follow", "--console-on", "--console-off") {
			return false
		}
		for _, a := range args {
			if strings.HasPrefix(a, "--console-level") || strings.HasPrefix(a, "--time-format") {
				return false
			}
		}
		return true
	case "ip":
		return ipReadonly(args)
	case "ss":
		return !hasArgFold(args, "-K", "--kill", "-D")
	case "netstat", "lsof":
		return true
	case "ping", "ping6", "ping4":
		if hasArgFold(args, "-f") {
			return false
		}
		for _, a := range args {
			if a == "-c" {
				return true
			}
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && len(a) > 2 && a[1] == 'c' && a[2] >= '0' && a[2] <= '9' {
				return true
			}
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.HasSuffix(a, "c") {
				return true
			}
		}
		return false
	case "dig", "nslookup", "host", "traceroute", "tracepath":
		return true
	case "arp":
		return !hasArgFold(args, "-d", "-s", "--delete", "--set", "-f", "--file")
	case "curl":
		return curlReadonly(args)
	case "nmcli":
		return nmcliReadonly(args)
	case "apt-cache":
		return !hasArgFold(args, "genpkglist", "gencaches", "genindexes", "clean")
	case "apt":
		fp := firstPositional(args)
		return fp == "list" || fp == "show" || fp == "search" || fp == "policy" || fp == "depends" || fp == "rdepends" || fp == "changelog"
	case "dpkg":
		queryFlags := map[string]bool{
			"-l": true, "--list": true, "-s": true, "--status": true, "-L": true, "--listfiles": true,
			"-p": true, "--print-avail": true, "-S": true, "--search": true, "-W": true, "--show": true,
		}
		saw := false
		for _, a := range args {
			if !strings.HasPrefix(a, "-") {
				continue
			}
			if queryFlags[a] || strings.HasPrefix(a, "--showformat") {
				saw = true
				continue
			}
			return false
		}
		return saw
	case "rpm":
		if anyArgPrefix(args, "--install", "--upgrade", "--erase", "--freshen", "--import", "--rebuilddb", "--setperms", "--setugids", "--restore") {
			return false
		}
		sawQuery := false
		for _, a := range args {
			if !strings.HasPrefix(a, "-") {
				continue
			}
			if strings.HasPrefix(a, "--") {
				if a == "--query" || strings.HasPrefix(a, "--query") || a == "--all" || a == "--info" || a == "--list" || a == "--state" || a == "--whatrequires" || a == "--requires" || a == "--provides" || a == "--configfiles" || a == "--docfiles" || a == "--dump" || a == "--verify" || a == "--version" {
					sawQuery = true
					continue
				}
				return false
			}
			if curlFlagRe.MatchString(a) {
				if strings.ContainsAny(a[1:], "UFe") {
					return false
				}
				if strings.ContainsRune(a[1:], 'q') {
					sawQuery = true
				}
			} else {
				return false
			}
		}
		return sawQuery
	case "fdisk", "sfdisk", "gdisk", "sgdisk", "parted":
		return partitionListOnly(name, args)
	case "smartctl":
		if anyArgPrefix(args, "--test", "--smart", "--offlineauto", "--abort", "--saveauto", "-t", "-s", "-o", "-X", "-S") {
			return false
		}
		return true
	case "dmidecode":
		return !anyArgPrefix(args, "--dump-bin", "-u", "--dump")
	case "systemd-analyze":
		fp := firstPositional(args)
		switch fp {
		case "", "blame", "critical-chain", "time", "timespan", "unit-paths", "cat-config", "verify", "dump":
			return true
		}
		return false
	}
	return false
}

func ipReadonly(args []string) bool {
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			if a == "-f" || a == "-n" {
				i++
			}
			continue
		}
		pos = append(pos, a)
	}
	if len(pos) == 0 {
		return true
	}
	obj := pos[0]
	rest := pos[1:]
	switch obj {
	case "addr", "address", "a", "route", "r", "link", "l", "neigh", "n", "neighbor", "rule", "maddress", "mroute", "tunnel", "tun", "ntable":
	case "netns":
		fp := firstPositional(rest)
		return fp == "" || fp == "list" || fp == "show" || fp == "ls" || fp == "identify"
	default:
		return false
	}
	var words []string
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if strings.HasPrefix(a, "-") {
			if a == "-n" || a == "-f" {
				i++
			}
			continue
		}
		words = append(words, a)
	}
	if len(words) == 0 {
		return true
	}
	switch words[0] {
	case "show", "list", "lst", "ls", "get":
		return true
	}
	return false
}

func curlReadonly(args []string) bool {
	valueLong := map[string]bool{
		"--header": true, "--user-agent": true, "--max-time": true, "--connect-timeout": true,
		"--write-out": true, "--user": true, "--cookie": true, "--referer": true, "--resolve": true,
		"--cacert": true, "--noproxy": true, "--proxy": true, "--retry": true, "--retry-delay": true,
		"--retry-max-time": true, "--url": true, "--max-redirs": true,
	}
	safeLong := map[string]bool{
		"--silent": true, "--show-error": true, "--location": true, "--head": true, "--include": true,
		"--insecure": true, "--compressed": true, "--verbose": true, "--http1.1": true, "--http2": true,
		"--http2-prior-knowledge": true, "--fail": true, "--fail-with-body": true, "--globoff": true,
		"--no-buffer": true, "--no-keepalive": true, "--tlsv1.2": true, "--tlsv1.3": true, "--ipv4": true, "--ipv6": true,
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue
		}
		if strings.HasPrefix(a, "--") {
			name := a
			hasEq := false
			if idx := strings.Index(a, "="); idx >= 0 {
				name = a[:idx]
				hasEq = true
			}
			if safeLong[name] {
				continue
			}
			if valueLong[name] {
				if !hasEq {
					i++
				}
				continue
			}
			return false
		}
		// 短选项
		if len(a) < 2 {
			return false
		}
		first := a[1]
		switch first {
		case 'X', 'd', 'F', 'T', 'o', 'O', 'c', 'K', 'D', 'J', 'j', 'L' /* -L 是 location，安全，见下 */ :
			if first == 'L' {
				// 允许 -L 或 -sSL 之类的组合
				for _, r := range a[1:] {
					if !strings.ContainsRune("sSiILkv46qfGgL", r) {
						return false
					}
				}
				continue
			}
			return false
		case 's', 'S', 'i', 'I', 'k', 'v', '4', '6', 'q', 'f', 'g', 'G':
			for _, r := range a[1:] {
				if !strings.ContainsRune("sSiILkv46qfGg", r) {
					return false
				}
			}
			continue
		case 'H', 'A', 'm', 'w', 'u', 'b', 'e', 'x':
			if len(a) == 2 {
				if i+1 < len(args) {
					i++
				}
			}
			continue
		default:
			return false
		}
	}
	return true
}

func nmcliReadonly(args []string) bool {
	mut := map[string]bool{
		"up": true, "down": true, "connect": true, "disconnect": true, "modify": true,
		"add": true, "delete": true, "reload": true, "set": true, "on": true, "off": true,
		"clone": true, "edit": true, "import": true, "load": true, "rescan": true,
	}
	var pos []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		pos = append(pos, a)
	}
	if len(pos) == 0 {
		return true
	}
	if mut[pos[0]] {
		return false
	}
	switch pos[0] {
	case "general", "g", "device", "d", "connection", "c", "networking", "n", "radio", "r", "wifi", "w", "monitor":
		if len(pos) > 1 && mut[pos[1]] {
			return false
		}
		if len(pos) > 1 {
			switch pos[1] {
			case "status", "show", "list", "scan", "permissions", "logging", "hostname", "connectivity":
				return true
			}
			return false
		}
		return true
	}
	return false
}
