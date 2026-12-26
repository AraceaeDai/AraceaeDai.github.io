(()=>{
  const root=document.getElementById("gh-mcp-cli");
  if (!root) return;
  root.innerHTML = `<style>
    #gh-mcp-cli {display:grid;gap:14px;container-type:inline-size}
    #gh-mcp-cli .heading {font-weight:600;overflow-wrap:anywhere}
    #gh-mcp-cli {--background:var(--board-bg-color,#fff);--foreground:var(--post-text-color,#273648);--viz-series-1:#2084a4;--viz-series-2:#9970cd;margin:1.25em 0;color:var(--foreground)}
    #gh-mcp-cli .viz-controls {display:flex;gap:.5em;flex-wrap:wrap}
    #gh-mcp-cli button {margin:0;padding:.35em .8em;border-radius:.5em;font:inherit;font-size:.9em;line-height:1.6;color:inherit;background:transparent;border:1px solid currentColor;cursor:pointer}
    #gh-mcp-cli button[aria-pressed="true"] {background:var(--foreground);color:var(--background);font-weight:600}
    #gh-mcp-cli .text-small {font-size:.9em}
    #gh-mcp-cli .tag {position:static;background:none;color:inherit;padding:0;font-size:1em;white-space:normal}
    #gh-mcp-cli .route svg {display:block}
    #gh-mcp-cli .pair {display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:20px}
    #gh-mcp-cli .lane {display:grid;grid-template-rows:auto auto 1fr;min-width:0;gap:10px;--tone:var(--viz-series-1)}
    #gh-mcp-cli .lane + .lane {--tone:var(--viz-series-2)}
    #gh-mcp-cli .tag {display:flex;align-items:center;gap:8px;font-weight:500}
    #gh-mcp-cli .tag::before {content:"";background:var(--tone);width:10px;height:10px;border-radius:50%}
    #gh-mcp-cli .lane + .lane .tag::before {border-radius:2px}
    #gh-mcp-cli .route {display:grid;grid-template-columns:auto minmax(32px,1fr) auto;align-items:center;gap:10px}
    #gh-mcp-cli .route svg {width:100%;height:18px;color:color-mix(in srgb,var(--tone) 74%,var(--foreground))}
    #gh-mcp-cli .reply svg {transform:scaleX(-1)}
    #gh-mcp-cli .example {min-width:0;padding:12px;border-radius:10px;background:color-mix(in srgb,var(--tone) 8%,var(--background));border-top:2px solid var(--tone)}
    #gh-mcp-cli .payload {font:13px/1.6 ui-monospace,Consolas,monospace;white-space:pre-wrap;overflow-wrap:anywhere;margin-top:8px}
    @container (max-width:550px) {#gh-mcp-cli .pair{grid-template-columns:minmax(0,1fr)}}
  </style>
  <div class="heading">查询 cli/cli 仓库中最多 5 个开放的 PR</div>
  <div class="viz-controls" role="group" aria-label="选择调用环节">
    <button type="button" class="step-control" aria-pressed="false">了解用法</button>
    <button type="button" class="step-control" aria-pressed="true">发起调用</button>
    <button type="button" class="step-control" aria-pressed="false">读取结果</button>
    <button type="button" class="step-control" aria-pressed="false">遇到错误</button>
  </div>
  <div class="pair" aria-live="polite">
    <section class="lane">
      <div class="tag">CLI · GitHub CLI</div>
      <div class="route text-small">命令执行器
        <svg aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.5">
          <defs><marker id="ghcmdtip" orient="auto" markerUnits="userSpaceOnUse" refX="8" refY="5" markerWidth="10" markerHeight="10"><path d="M1 1L8 5 1 9" stroke-linejoin="round"/></marker></defs>
          <line x1="1" x2="98%" y1="50%" y2="50%" marker-end="url(#ghcmdtip)"/>
        </svg>gh 进程
      </div>
      <div class="example"><div class="kind text-small"></div><div class="payload"></div></div>
    </section>
    <section class="lane">
      <div class="tag">MCP · GitHub MCP Server</div>
      <div class="route text-small">MCP 客户端
        <svg aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.5">
          <defs><marker id="ghmcptip" orient="auto" markerUnits="userSpaceOnUse" refX="8" refY="5" markerWidth="10" markerHeight="10"><path d="M1 1L8 5 1 9" stroke-linejoin="round"/></marker></defs>
          <line x1="1" x2="98%" y1="50%" y2="50%" marker-end="url(#ghmcptip)"/>
        </svg>MCP 服务端
      </div>
      <div class="example"><div class="kind text-small"></div><div class="payload"></div></div>
    </section>
  </div>`;
  const buttons=Array.from(root.querySelectorAll("button"));
  const lanes=Array.from(root.querySelectorAll(".lane"));
  const steps=[
    [
      ["查看帮助 · 选项节选",`gh pr list --help

--repo <OWNER/REPO>
--state <string>
--limit <int>
--json <fields>`],
      ["tools/list · 工具定义摘要",`list_pull_requests

owner   string  必填
repo    string  必填
state   string  可选
perPage number  可选`]
    ],[
      ["命令与参数",`gh pr list --repo cli/cli --state open --limit 5 --json number,title`],
      ["tools/call · 参数节选",`{
  "name": "list_pull_requests",
  "arguments": {
    "owner": "cli", "repo": "cli",
    "state": "open", "perPage": 5
  }
}`]
    ],[
      ["模拟结果 · 标准输出与退出码",`stdout
[
  {"number":42,"title":"修正拼写"}
]

exit code  0`],
      ["模拟结果 · 内容简写",`isError  false
content
  type  text
  text  #42 修正拼写`]
    ],[
      ["模拟失败 · 仓库不存在",`stderr
  找不到仓库

exit code  1`],
      ["模拟工具执行失败 · 仓库不存在",`isError  true
content
  type  text
  text  找不到仓库`]
    ]
  ];
  function show(step){
    const i=Number.isInteger(step)&&steps[step]?step:1;
    buttons.forEach((b,j)=>b.setAttribute("aria-pressed",String(i===j)));
    lanes.forEach((lane,j)=>{
      lane.querySelector(".kind").textContent=steps[i][j][0];
      lane.querySelector(".payload").textContent=steps[i][j][1];
      lane.querySelector(".route").classList.toggle("reply",i>=2);
    });
  }
  buttons.forEach((b,i)=>b.addEventListener("click",()=>{
    show(i);
  }));
  show(1);
})();
