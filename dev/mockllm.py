#!/usr/bin/env python3
"""本地 Mock LLM 服务（仅用于自测与演示，不需要真实 API Key）。

用法:
    python3 dev/mockllm.py --port 18080

然后在界面“接口与模型设置”中选择“自定义接口”：
    API 格式: OpenAI 兼容
    Base URL: http://127.0.0.1:18080/v1
    模型名称: mock-diagnose
    API Key:  留空即可（localhost 允许为空）

它会模拟一个会调用工具的诊断助手：先查系统信息，再执行只读命令，最后给出中文总结；
如果用户消息里包含“报告”，还会调用 write_report 把报告写到 U 盘 data/reports/。
"""

import argparse
import json
import sys
import time
import uuid
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

MODELS = ["mock-diagnose", "mock-fast"]


def chunk(delta=None, finish=None):
    return {
        "id": "chatcmpl-mock",
        "object": "chat.completion.chunk",
        "created": int(time.time()),
        "model": "mock-diagnose",
        "choices": [{"index": 0, "delta": delta or {}, "finish_reason": finish}],
    }


def plan(messages):
    """根据消息历史决定下一步：返回 ('tool', name, args) 或 ('text', content, reasoning)。"""
    last_user = ""
    for m in reversed(messages):
        if m.get("role") == "user":
            last_user = m.get("content", "")
            break

    # 找到最后一条 user 之后的消息
    tail = []
    for m in reversed(messages):
        if m.get("role") == "user":
            break
        tail.append(m)
    tail.reverse()

    # 通过 tool_call_id 关联助手消息里的工具名（OpenAI 的 tool 消息不一定带 name 字段）
    id_to_name = {}
    for m in tail:
        if m.get("role") == "assistant":
            for tc in m.get("tool_calls") or []:
                fn = tc.get("function") or {}
                if tc.get("id") and fn.get("name"):
                    id_to_name[tc["id"]] = fn["name"]

    tool_msgs = []
    for m in tail:
        if m.get("role") == "tool":
            name = m.get("name") or id_to_name.get(m.get("tool_call_id", ""), "")
            tool_msgs.append({"name": name, "content": m.get("content", "")})
    last_tool = tool_msgs[-1] if tool_msgs else None

    if last_tool is None:
        if "网络" in last_user or "网" in last_user:
            return ("tool", "get_network_info", {})
        if "日志" in last_user or "错误" in last_user:
            return ("tool", "get_logs", {"source": "journal", "lines": 30})
        return ("tool", "get_system_info", {})

    last_name = last_tool.get("name", "")
    tool_content = last_tool.get("content", "")

    if last_name == "get_system_info" and len(tool_msgs) == 1:
        return ("tool", "run_shell", {"command": "uptime && df -h / | tail -n 2"})

    if last_name == "run_shell" and len(tool_msgs) == 2 and "报告" in last_user:
        report = (
            "## 问题现象\n用户请求对当前 Linux 主机进行排查（Mock 演示数据）。\n\n"
            "## 排查过程与关键证据\n1. 获取了系统发行版、内核、CPU/内存与磁盘使用情况。\n"
            "2. 执行 `uptime` 与 `df -h /` 确认系统负载和根分区空间正常。\n\n"
            "## 根因分析\n这是本地 Mock 模型生成的演示报告，不代表真实故障。\n\n"
            "## 处理措施\n无需处理。接入真实模型后，这里会给出真实排查结论与修复命令。\n\n"
            "## 后续建议\n在“接口与模型设置”中切换到 DeepSeek / GLM / Kimi / 通义千问 / GPT / Grok 等真实接口。\n"
        )
        return ("tool", "write_report", {"title": "系统健康排查报告", "content": report})

    if last_name == "get_network_info":
        text = (
            "## 网络排查结果（Mock）\n\n"
            "已读取网卡地址、路由表、DNS 配置与监听端口。\n\n"
            "- **网卡与路由**：命令输出正常返回，未发现异常丢包。\n"
            "- **DNS 配置**：已读取 `/etc/resolv.conf`。\n"
            "- **建议**：如果真实环境无法联网，请优先检查默认路由与 DNS 解析。\n\n"
            "> 提示：当前回复来自本地 Mock 服务，仅用于演示界面与工具流程。\n"
        )
        reasoning = "用户想排查网络问题。我已经拿到网络信息，接下来按网卡、路由、DNS 三部分总结。"
        return ("text", text, reasoning)

    if last_name == "get_logs":
        text = (
            "## 最近日志概览（Mock）\n\n"
            "已通过 `journalctl` 读取最近 30 行系统日志（工具返回内容见上方卡片）。\n\n"
            "1. 先看是否有 `error` / `failed` 关键字。\n"
            "2. 再结合对应服务的 `systemctl status <unit>` 判断。\n\n"
            "如需真实分析，请在设置中接入真实大模型。\n"
        )
        return ("text", text, "日志已读取，接下来给出排查步骤。")

    if last_name == "write_report":
        text = (
            "已根据排查结果生成报告并保存到 U 盘的 `data/reports/` 目录。\n\n"
            "- 报告文件路径见上方工具卡片输出。\n"
            "- 你可以直接拔下 U 盘，把报告带到其他机器查看。\n\n"
            "```bash\nls -lh data/reports/\n```\n\n"
            "如果还需要继续排查，直接告诉我新的现象即可。\n"
        )
        return ("text", text, "报告已经写入 U 盘，接下来告知用户保存位置。")

    # 默认最终总结
    text = (
        "## 排查结论（Mock）\n\n"
        "已完成初步检查：系统信息与基础命令均正常返回。\n\n"
        "**关键观察：**\n"
        "- 系统信息工具返回了发行版、内核、内存与磁盘数据（见上方输出）。\n"
        "- `uptime` 与 `df -h /` 显示系统负载和根分区容量正常。\n\n"
        "**建议下一步：**\n"
        "1. 在设置中切换到真实大模型接口（DeepSeek、GLM、Kimi、通义千问、GPT、Grok 等）。\n"
        "2. 在右上角切换权限模式：只读诊断 / 询问模式 / 自主模式 / 完全访问。\n"
        "3. 输入更具体的故障现象，例如“网络连不上”“服务启动失败”。\n\n"
        "```bash\nuname -a\nsystemctl --failed --no-pager\n```\n\n"
        f"> 工具返回摘要：{tool_content.splitlines()[0] if tool_content else '（无）'}\n"
    )
    reasoning = "已经收集到系统信息和命令输出，信息足够了，现在整理结论和建议回复用户。"
    return ("text", text, reasoning)


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        sys.stderr.write("[mockllm] %s - %s\n" % (self.address_string(), fmt % args))

    def _send_json(self, status, obj):
        data = json.dumps(obj, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        if self.path.rstrip("/") in ("/v1/models", "/models"):
            self._send_json(200, {"object": "list", "data": [{"id": m, "object": "model"} for m in MODELS]})
        elif self.path == "/healthz":
            self._send_json(200, {"ok": True})
        else:
            self._send_json(404, {"error": {"message": "not found"}})

    def _stream(self, steps):
        """steps: list of event dicts, then [DONE]"""
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream; charset=utf-8")
        self.send_header("Cache-Control", "no-cache")
        self.send_header("Connection", "close")
        self.end_headers()
        try:
            for item in steps:
                if item is None:
                    self.wfile.write(b"data: [DONE]\n\n")
                else:
                    data = json.dumps(item, ensure_ascii=False)
                    self.wfile.write(("data: " + data + "\n\n").encode("utf-8"))
                self.wfile.flush()
                time.sleep(0.03)
        except (BrokenPipeError, ConnectionResetError):
            pass

    def do_POST(self):
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b"{}"
        try:
            req = json.loads(raw.decode("utf-8"))
        except Exception:
            self._send_json(400, {"error": {"message": "invalid json"}})
            return

        path = self.path.split("?")[0].rstrip("/")
        if not (path.endswith("/chat/completions") or path == "/v1/chat/completions"):
            self._send_json(404, {"error": {"message": "unsupported path: " + path}})
            return

        messages = req.get("messages") or []
        stream = req.get("stream", False)
        if not req.get("tools"):
            # 无工具声明的请求（例如“测试连接”）直接回复 OK
            last_user = next((m.get("content", "") for m in reversed(messages) if m.get("role") == "user"), "")
            action = ("text", "OK", "") if "请只回复" in last_user else ("text", "OK（mock）", "")
        else:
            action = plan(messages)

        if not stream:
            msg = {"role": "assistant", "content": ""}
            finish = "stop"
            if action[0] == "tool":
                _, name, args = action
                msg["content"] = None
                msg["tool_calls"] = [{
                    "id": "call_" + uuid.uuid4().hex[:8],
                    "type": "function",
                    "function": {"name": name, "arguments": json.dumps(args, ensure_ascii=False)},
                }]
                finish = "tool_calls"
            else:
                _, text, reasoning = action
                msg["content"] = text
                msg["reasoning_content"] = reasoning
            self._send_json(200, {"choices": [{"index": 0, "message": msg, "finish_reason": finish}]})
            return

        steps = []
        if action[0] == "tool":
            _, name, args = action
            call_id = "call_" + uuid.uuid4().hex[:8]
            steps.append(chunk({"role": "assistant", "content": None, "tool_calls": [{
                "index": 0, "id": call_id, "type": "function",
                "function": {"name": name, "arguments": json.dumps(args, ensure_ascii=False)},
            }]}))
            steps.append(chunk({}, "tool_calls"))
            steps.append(None)
            self._stream(steps)
            return

        _, text, reasoning = action
        if reasoning:
            for i in range(0, len(reasoning), 18):
                steps.append(chunk({"reasoning_content": reasoning[i:i + 18]}))
        # 按行/小段流式输出
        buf = ""
        for ch in text:
            buf += ch
            if len(buf) >= 14 or ch == "\n":
                steps.append(chunk({"content": buf}))
                buf = ""
        if buf:
            steps.append(chunk({"content": buf}))
        steps.append(chunk({}, "stop"))
        steps.append(None)
        self._stream(steps)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--host", default="127.0.0.1")
    ap.add_argument("--port", type=int, default=18080)
    args = ap.parse_args()
    srv = ThreadingHTTPServer((args.host, args.port), Handler)
    print(f"[mockllm] listening on http://{args.host}:{args.port}  (OpenAI 兼容 Base URL: http://{args.host}:{args.port}/v1)")
    try:
        srv.serve_forever()
    except KeyboardInterrupt:
        print("\n[mockllm] bye")


if __name__ == "__main__":
    main()
