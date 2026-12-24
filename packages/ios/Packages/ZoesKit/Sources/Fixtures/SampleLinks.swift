import Wire

public enum SampleLinks {
    public static let agentId = "a-done"

    public static var messages: [ServerMessage] {
        let items = Sample.chatItems(items)
        return [.agentTimeline(AgentTimeline(agentId: agentId, epoch: 1, items: items, hasOlder: false, maxSeq: items.last?.seq ?? 0))]
    }

    static let items = ###"""
        [
          {"id": "u1", "kind": "user", "text": "Chart Q3 sales, and link what you read."},
          {"id": "t1", "kind": "tool", "call": {"toolUseId": "tu-1", "status": "ok", "durationMs": 30, "output": "{}", "name": "mcp__zoes__html_render", "detail": {
            "kind": "other", "name": "mcp__zoes__html_render", "input": {"title": "Q3 sales by region", "html": "<!doctype html><html><head><meta charset='utf-8'><title>Q3 sales</title><style>body{font:16px system-ui;margin:24px;color:#222}.bar{height:26px;line-height:26px;background:#5546d9;margin:8px 0;border-radius:6px;color:#fff;padding-left:10px}a{display:block;margin:14px 0;color:#5546d9}</style></head><body><h1>Q3 sales by region</h1><div class='bar' style='width:80%'>North 80</div><div class='bar' style='width:55%'>South 55</div><div class='bar' style='width:30%'>West 30</div><a href='https://en.wikipedia.org/wiki/Bar_chart'>How to read a bar chart</a><a href='https://en.wikipedia.org/wiki/Sales' target='_blank'>What counts as a sale</a><a href='#notes'>Notes</a><h2 id='notes'>Notes</h2><p>Figures are in thousands.</p></body></html>"}}}},
          {"id": "a1", "kind": "assistant", "text": "The chart is above. I read these on the way:\n\n- [SwiftUI](https://en.wikipedia.org/wiki/SwiftUI) on Wikipedia\n- [Tailscale on the App Store](https://apps.apple.com/app/tailscale/id1470499037)\n- [A server that is down](http://127.0.0.1:59999/)\n- [The report](report.html) in this project"},
          {"id": "r1", "kind": "result", "ok": true, "durationMs": 4200}
        ]
        """###
}
