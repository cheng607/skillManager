/* skillm local UI — thin client: every action goes through /api/exec -> core. */
const $=(s,r=document)=>r.querySelector(s);
const $$=(s,r=document)=>Array.from(r.querySelectorAll(s));
const esc=s=>String(s??'').replace(/[&<>"]/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]));
// Colors are user-supplied (group create --color) and land inside style="".
// Allow only real CSS color tokens; anything else falls back to a fixed color.
// This blocks stored XSS via values like `red;background:url(javascript:...)`.
const safeColor=(c,fallback='#B9B9B0')=>{
  const v=String(c??'').trim();
  if(/^#[0-9a-fA-F]{3,8}$/.test(v))return v;
  if(/^(rgb|rgba|hsl|hsla)\([\d.,%\s]+\)$/.test(v))return v;
  if(/^[a-zA-Z]{3,20}$/.test(v))return v;
  return fallback;
};
const UNGROUPED='未分组';
const PALETTE=['#007AFF','#AF52DE','#30B0C7','#34C759','#FF9500','#FF2D55','#5856D6','#A2845E'];

const state={page:'library',view:'grid',sort:'recent',sel:null,tab:'over',q:'',grp:null,flag:null,impMode:'copy',
  modal:null,plan:null,intake:null,intakeOpen:false,intakeSel:new Set(),intakeBusy:false,intakeQuiet:false,intakeManaged:false,
  busy:false,repo:null,drawer:false,cp:null,upstream:null,progress:null,selected:new Set(),selectMode:false,adapterDir:'',discover:null,catalog:[],hidden:[],deck:null,grpOpen:true,toolsOpen:true,viewsOpen:true,eff:null,effTool:'',effFilter:'all',mx:null};
let DATA=[],GROUPS=[],TOOLS=[],CPS=[],REPORT={verify:{entries:[],ok:0,bad:0}};

async function api(argv){
  let j,text;
  // Wails desktop shell exposes a bound Exec; the local-web shell uses HTTP.
  if(window.go?.main?.App?.Exec){
    j=await window.go.main.App.Exec(argv);
  }else{
    // The local-web shell injects a per-process bearer token into index.html.
    // Same-origin JS can read it; a cross-site page cannot, which is what makes
    // the shell's token check a real CSRF barrier.
    const tokenMeta=document.querySelector('meta[name="skillm-token"]');
    const headers={'Content-Type':'application/json'};
    if(tokenMeta)headers.Authorization='Bearer '+(tokenMeta.content||'');
    const r=await fetch('/api/exec',{method:'POST',headers,
      body:JSON.stringify({argv})});
    text=await r.text();
    try{j=JSON.parse(text);}catch(e){throw new Error(text.slice(0,300)||'core returned non-JSON');}
  }
  if(!j) throw new Error('empty result from core');
  if(Array.isArray(j.events)) j.events.forEach(onCoreEvent);
  // 错误码要跟着 Error 一起抛出来：E_REPO_MISSING 和「网络抖动」在界面上
  // 该给完全不同的出口，只看 msg 字符串判断会随文案改动而失效。
  if(!j.ok){const err=new Error(j.error?.msg||'command failed');err.code=j.error?.code;throw err;}
  return j;
}
function onCoreEvent(ev){
  if(!ev||ev.event!=='progress')return;
  if(!state.progress)return;
  state.progress.step=ev.step||state.progress.step;
  state.progress.total=ev.total||state.progress.total;
  state.progress.phase=ev.phase||'';
  state.progress.op=ev.op||'';
  const line=`${ev.phase||''} ${ev.op||''} (${ev.step||0}/${ev.total||0})`;
  if(state.progress.lines[state.progress.lines.length-1]!==line)state.progress.lines.push(line);
  paintProgress();
}
function paintProgress(){
  const box=document.querySelector('#progressBox');if(!box||!state.progress)return;
  const p=state.progress,pct=p.total?Math.round((p.step||0)/p.total*100):0;
  box.innerHTML=`<div class="pgrow"><span>${p.done?'完成':'执行中'} · ${esc(p.op||'准备')}</span><span class="mono">${p.step||0}/${p.total||0}</span></div>
    <div class="pgbar"><i style="width:${pct}%"></i></div>
    <div class="pglog">${p.lines.slice(-5).map(x=>'· '+esc(x)).join('<br>')||'等待 core 返回事件…'}</div>`;
}
// run 的失败原因留一份：调用方（比如初始化弹窗）要把错留在原地看，
// 而不是只飘一条两秒就消失的 toast。
let lastError='';
async function run(argv,msg){
  if(state.busy){toast('还有操作正在执行，请稍候',true);return null;}
  state.busy=true;
  try{
    const j=await api(argv);
    if(msg)toast(msg);
    await load();
    return j;
  }catch(e){lastError=e.message;toast('错误：'+e.message,true);console.error(e);return null;}
  finally{state.busy=false;}
}

// A failed read-only command (e.g. doctor on an uninitialized repo) must not
// blank the whole page — the UI needs the result so it can offer a fix.
async function safeApi(argv){
  try{return await api(argv);}
  catch(e){return {ok:false,data:{},error:{msg:e.message,code:e.code}};}
}

function fmt(t){if(!t)return '—';const d=new Date(t);return isNaN(d)?String(t):`${d.getMonth()+1}/${d.getDate()}`;}
function tint(s){let h=0;for(let i=0;i<s.length;i++)h=(h*31+s.charCodeAt(i))%360;return{bg:`hsl(${h} 70% 94%)`,fg:`hsl(${h} 56% 42%)`};}
const grpColor=n=>safeColor((GROUPS.find(g=>g.name===n)||{}).color);

async function load(){
  const [sk,gr,to,doc,info,cp,ad,ef,mx]=await Promise.all([
    safeApi(['skill','list']),safeApi(['group','list']),safeApi(['tool','list']),safeApi(['doctor']),safeApi(['repo','info']),safeApi(['checkpoint','list']),
    safeApi(['tool','adapter','list']),safeApi(['effective']),safeApi(['matrix'])
  ]);
  state.repo=info.ok?info.data:null;
  // 仓库没初始化时 core 报 E_REPO_MISSING，doctor / skill list 会连带全部失败。
  // 这不是「出错」，是「还没开始」：界面要给引导，而不是让用户看空白。
  state.repoMissing=!info.ok&&info.error?.code==='E_REPO_MISSING';
  state.repoError=info.ok?'':(info.error?.msg||'');
  state.adapterDir=ad.data.dir||'';
  const top=$('#topRepo');
  if(top){top.textContent=state.repo?.path||'未初始化';top.classList.toggle('warn',state.repoMissing);}
  DATA=(sk.data.skills||[]).map(s=>({
    id:s.id,title:s.id,desc:s.description||'（这个 skill 还没有 description）',
    grp:s.group,tags:s.tags||[],enabled:s.enabled,source:s.source,from:s.from,
    manifest:s.manifest,addedAt:s.addedAt,upd:fmt(s.addedAt),bindings:s.bindings||[],
    ver:'',bad:null,upstream:null,fresh:false
  }));
  GROUPS=gr.data.groups||[];
  // doctor 失败时 doc.data 是 {}，直接赋值会让 `REPORT.verify.entries` 抛
  // TypeError，render() 整个不执行 —— 表现就是整页空白（侧栏也空）。
  // 这里给出形状完整的默认值，任何一路失败都不该拖垮渲染。
  REPORT=Object.assign({verify:{entries:[],ok:0,bad:0}},doc.data||{});
  CPS=cp.data.items||[];
  // 生效视图失败（比如 core 版本比界面旧）不能拖垮整页：给一个形状完整的空结果，
  // 页面照样能打开，只是会说明取不到。
  state.eff=ef.ok?ef.data:{tools:[],summary:{},repoReady:false,notice:ef.error?.msg||''};
  // 矩阵是同一份数据的另一种切法：取不到就退化成空表，而不是让整页打不开。
  state.mx=mx.ok?mx.data:{tools:[],rows:[],repoReady:false,notice:mx.error?.msg||''};
  const effTools=state.eff.tools||[];
  if(!effTools.some(t=>t.tool===state.effTool)){
    state.effTool=((effTools.find(t=>t.status==='detected')||effTools[0])||{}).tool||'';
  }
  TOOLS=(to.data.tools||[]).map(t=>({
    id:t.id,name:t.name,skillsDir:t.skillsDir,status:t.status,inUse:t.inUse,method:t.method,
    source:t.source||'builtin',editable:!!t.editable,path:t.adapterPath||'',
    marker:t.marker||'SKILL.md',manifest:t.manifest||'SKILL.md',
    candidates:t.candidates||[],error:t.error||'',
    bindings:t.bindings||0,
    modes:t.modes||[],precedence:t.precedence||[],maxDepth:t.maxDepth||1,
    dedupeKey:t.dedupeKey||'path',manifestMustBeReal:!!t.manifestMustBeReal,
    projectDirs:t.projectDirs||[],sharedDirs:t.sharedDirs||[],
    verified:t.verified||null,disableMode:t.disableMode||'',disableNote:t.disableNote||'',
    linked:((REPORT.verify&&REPORT.verify.entries)||[]).some(e=>e.tool===t.id),
    health:t.status==='detected'?'ok':'unsupported'
  }));
  state.hidden=to.data.hidden||[];
  render();
  // 首屏静默排查一次，让顶栏刷新按钮带出「还有几个没入库」的数字。
  // 只读、不弹层；收编之后由 plan() 主动重跑，这里不重复跑。
  if(!state.intakeQuiet&&state.repo&&state.repo.path){
    state.intakeQuiet=true;
    setTimeout(()=>intakeScan(true),600);
  }
}

// primaryTool is the first detected tool — 只给批量操作当默认值用。它不代表
// 「用户正在看的那个工具」，所以任何「扫描哪个目录」的决定都不能拿它当答案
// （0.3 的收编入口就是这么扫错工具的：本机第一个 detected 是 Pi，不是 WorkBuddy）。
const primaryTool=()=>(TOOLS.find(t=>t.status==='detected')||{}).id||'';
function b64(str){
  const bytes=new TextEncoder().encode(str);let s='';
  for(const b of bytes)s+=String.fromCharCode(b);
  return btoa(s);
}

// runDiscover opens the "connect a tool" panel and fills it with what the core
// finds on this machine, so the user never has to know a directory by heart.
async function runDiscover(){
  state.modal=null;
  state.discover={loading:true,items:[],error:''};
  render();
  try{
    const j=await api(['tool','discover']);
    state.catalog=j.data.catalog||state.catalog;
    state.discover={loading:false,items:j.data.tools||[],error:''};
  }catch(e){
    state.discover={loading:false,items:[],error:e.message};
  }
  render();
}

function filtered(){
  let a=DATA.slice();
  if(state.flag==='on')a=a.filter(s=>s.enabled);
  if(state.flag==='off')a=a.filter(s=>!s.enabled);
  if(state.grp)a=a.filter(s=>state.grp===UNGROUPED?!s.grp:s.grp===state.grp);
  if(state.q){const q=state.q.toLowerCase();a=a.filter(s=>
    (s.id+s.desc+s.tags.join('')+(s.grp||'')+UNGROUPED).toLowerCase().includes(q));}
  if(state.sort==='name')a.sort((x,y)=>x.id.localeCompare(y.id));
  else a.sort((x,y)=>String(y.addedAt).localeCompare(String(x.addedAt)));
  return a;
}

/* ---------------- 渲染 ---------------- */
function renderSide(){
  if(state.repoMissing)return renderSideEmpty();
  const ungrouped=DATA.filter(s=>!s.grp).length;
  const repo=state.repo||{};
  // 分区标题「仓库」留在侧栏；三个分类（全部/启用/停用）搬去主区工具行，
  // 所以标题下面直接接「分组」这个子级，不再有那三行导航。
  const gOpen=state.grpOpen!==false;
  // 工具 / 视图两段和「分组」用同一套行：同样 30px、同样 hover 才出箭头、
  // 同样可折叠。它们本来只是 11px 标签，和 12.5px 的条目混在一列里像两套字。
  const tOpen=state.toolsOpen!==false, vOpen=state.viewsOpen!==false;
  // 四段的右侧一律是一个数：仓库 = skill 数、分组 = 分组数、工具 = 适配器数、
  // 视图 = 2。以前分组行在收起时把「当前分组名」挤在这个位置上，于是四行里
  // 只有它右边不是数字，还因为「+」占位比别的数字靠左 25px。
  // 「未分组」是桶不是分组，不计数——仓库页副标题的「N 个分组」也是这么算的，
  // 两处必须同口径。
  const gCount=GROUPS.length;
  const chev=`<svg class="chev" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4.6 6.4l3.4 3.4 3.4-3.4"/></svg>`;
  const secHead=(key,label,n,open)=>`<div class="srow grphead sechead${open?'':' folded'}" data-act="togglesec" data-sec="${key}" title="${open?'收起':'展开'}${label}列表">
      <span class="hl"><span class="lbl">${label}</span>${chev}</span>
      <span class="hr"><em>${n}</em></span></div>`;
  // 「仓库」这一行既是分区标题，也是「全部 skill」的入口。高亮只取决于
  // 「在仓库页还是进了某个分组」——启用/停用只是一个筛选，不该让这一行的
  // 字重和计数颜色跟着变，否则同一行在三种筛选下长相不一致。
  const allOn=state.page==='library'&&!state.grp;
  $('#side').innerHTML=`
    <div class="repocard">
      <div class="n"><i></i>我的 skill 仓库</div>
      <div class="p" title="${esc(repo.path||'')}">${esc(repo.path||'未初始化')}</div>
      <div class="s"><em>${DATA.length} 个</em><span>${((repo.bytes||0)/1024).toFixed(0)} KB</span><span>${repo.git?'git 已跟踪':'本地目录'}</span></div>
    </div>
    <button class="srow sect${allOn?' on':''}" data-act="allskills" title="显示仓库里全部 skill">
      <span class="lbl">仓库</span><span class="c">${DATA.length}</span>
    </button>
    <div class="srow grphead${gOpen?'':' folded'}" data-act="togglegrp" title="${gOpen?'收起分组':'展开分组'}">
      <span class="hl"><span class="lbl">分组</span><svg class="chev" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4.6 6.4l3.4 3.4 3.4-3.4"/></svg></span>
      <span class="hr"><em>${gCount}</em><button class="plus" data-act="newgroup" title="新建分组">+</button></span>
    </div>
    <div class="foldbody${gOpen?'':' closed'}"><div class="foldin">
    <div class="nav">
      ${GROUPS.map(g=>`<button class="navitem gnav ${state.grp===g.name?'on':''}" data-grp="${esc(g.name)}" title="拖 skill 到这里归类">
        <span class="dot" style="background:${safeColor(g.color)}"></span><span>${esc(g.name)}</span>
        <span class="c">${DATA.filter(s=>s.grp===g.name).length}</span>
        <span class="gmore" data-gmenu="${esc(g.name)}" title="重命名 / 改颜色 / 删除">···</span>
      </button>`).join('')}
      ${ungrouped?`<button class="navitem gnav ${state.grp===UNGROUPED?'on':''}" data-grp="${UNGROUPED}">
        <span class="dot" style="background:transparent;border:1px dashed var(--line-2)"></span><span>${UNGROUPED}</span><span class="c">${ungrouped}</span>
      </button>`:''}
    </div>
    <div class="ghint">把卡片拖进分组即可归类</div>
    </div></div>
    ${secHead('tools','工具',TOOLS.length,tOpen)}
    <div class="foldbody${tOpen?'':' closed'}"><div class="foldin"><div class="nav">
      ${TOOLS.filter(t=>t.linked||t.status==='detected').map(t=>`<button class="navitem" data-page="tools">
        <span class="dot" style="background:${t.linked?'var(--accent-line)':'var(--warn)'}"></span>
        <span>${t.name}</span><span class="st">${t.linked?'已接入':'可用'}</span></button>`).join('')}
      ${TOOLS.some(t=>!t.linked&&t.status!=='detected')?`<button class="navitem" data-page="tools" title="适配器已在，但本机没有它们的技能目录">
        <span class="dot" style="background:var(--line-2)"></span>
        <span>其余 ${TOOLS.filter(t=>!t.linked&&t.status!=='detected').length} 个工具</span><span class="st">未找到目录</span></button>`:''}
    </div></div></div>
    ${secHead('views','视图',2,vOpen)}
    <div class="foldbody${vOpen?'':' closed'}"><div class="foldin"><div class="nav">
      <button class="navitem ${state.page==='effective'?'on':''}" data-page="effective" title="工具此刻真正会加载什么，以及没加载的原因">
        <svg class="ico" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><path d="M1.8 8S4.2 3.8 8 3.8 14.2 8 14.2 8 11.8 12.2 8 12.2 1.8 8 1.8 8z"/><circle cx="8" cy="8" r="1.7"/></svg>
        <span>生效视图</span><span class="st">${(state.eff?.summary?.effective)||0} 生效</span></button>
      <button class="navitem ${state.page==='matrix'?'on':''}" data-page="matrix" title="skill × 工具：一屏看完全部接入与缺口">
        <svg class="ico" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><rect x="2" y="2.6" width="12" height="10.8" rx="1.6"/><path d="M2 6h12M6.4 2.6v10.8M11 2.6v10.8"/></svg>
        <span>矩阵</span><span class="st">${(state.mx?.tools?.length)||0} 工具</span></button>
    </div></div></div>
    <div class="sfoot">
      <button class="btn sm" style="width:100%;justify-content:center" data-page="doctor">
        <span class="spill warn" style="width:5px;height:5px"></span>体检 · ${(REPORT.issues??REPORT.verify?.bad??0)} 项待处理
      </button>
      <button class="btn sm" style="width:100%;justify-content:center;margin-top:8px" data-page="history">
        <span class="spill" style="width:5px;height:5px;background:var(--accent)"></span>检查点 · ${CPS.length} 个</button>
      <div class="kv2" style="margin-top:8px"><span>内容</span><span class="mono">${((repo.bytes||0)/1024).toFixed(0)} KB · 一份</span></div>
      <div class="kv2"><span>工具目录</span><span class="mono">${repo.bindings||0} 条链接</span></div>
    </div>`;
}

/* 仓库还没建时的侧栏。这里不列一堆 0 分的导航（点了也没内容），
   只留两个事实：还没有仓库、以及建它的入口。 */
function renderSideEmpty(){
  $('#side').innerHTML=`
    <div class="repocard nb">
      <div class="n"><i></i>我的 skill 仓库</div>
      <div class="p">还没有仓库</div>
      <div class="s"><em>0 个 skill</em><span>未挂载</span></div>
    </div>
    <div class="h5">仓库</div>
    <div class="sidehint">
      <p>仓库是 skill 的唯一副本。建好之后，工具目录里只放指回来的链接，内容永远只有这一份。</p>
      <button class="btn sm pri" style="width:100%;justify-content:center" data-act="initrepo">初始化仓库</button>
      <button class="btn sm" style="width:100%;justify-content:center;margin-top:8px" data-page="effective" title="不写盘，只看工具目录里现在有什么">先看工具目录里有什么</button>
    </div>`;
}

function cardHTML(s,o){
  o=o||{};
  const t=tint(s.id),off=!s.enabled;
  // 弹层里的卡片不放 drag / title：遮罩挡住了侧栏分组，拖拽无处可放
  const pick=state.selectMode?` data-pick="${esc(s.id)}"`
    :o.nodrag?` data-skill="${esc(s.id)}"`
    :` data-skill="${esc(s.id)}" draggable="true" title="拖动可放入左侧分组"`;
  // o.delay 只在「摊开的分组弹层」里传：卡片错开 20ms 落位，像把整叠一张张掀开
  return `<button class="card ${state.sel===s.id?'sel':''} ${off?'off':''} ${state.selected.has(s.id)?'picked':''}" ${o.delay!=null?`style="animation-delay:${o.delay}ms"`:''} ${pick}>${state.selectMode?`<span class="pickbox">${state.selected.has(s.id)?'✓':''}</span>`:''}
    <div class="chead"><div class="tile" style="background:${t.bg};color:${t.fg}">${s.id[0].toUpperCase()}</div>
      <div class="tt"><div class="nm">${esc(s.id)}</div></div></div>
    <p class="cdesc">${esc(s.desc)}</p>
    <div class="tags"><span class="gchip" style="--gc:${grpColor(s.grp)}"><i></i><span>${s.grp?esc(s.grp):UNGROUPED}</span></span>
      ${s.tags.map(x=>`<span class="tag">${esc(x)}</span>`).join('')}</div>
    <div class="cfoot"><span class="use ${off?'none':''}"><i></i>${off?'已停用 · 全部读不到':'启用中'}</span>
      <span class="time">${esc(s.upd)}</span></div>
  </button>`;
}
function rowHTML(s){
  const t=tint(s.id);
  return `<button class="row ${state.sel===s.id?'sel':''} ${s.enabled?'':'off'} ${state.selected.has(s.id)?'picked':''}" ${state.selectMode?`data-pick="${esc(s.id)}"`:`data-skill="${esc(s.id)}" draggable="true"`}>${state.selectMode?`<span class="pickedot">${state.selected.has(s.id)?'✓':''}</span>`:''}
    <div class="tile" style="width:26px;height:26px;font-size:11px;border-radius:6px;background:${t.bg};color:${t.fg}">${s.id[0].toUpperCase()}</div>
    <span class="nm">${esc(s.id)}</span><span class="ds">${esc(s.desc)}</span>
    <span class="tg"><span class="gchip" style="--gc:${grpColor(s.grp)}"><i></i><span>${s.grp?esc(s.grp):UNGROUPED}</span></span>${s.tags.slice(0,1).map(x=>`<span class="tag">${esc(x)}</span>`).join('')}</span>
    <span class="mini">${s.enabled?'启用中':'已停用'}</span><span class="tm">${esc(s.upd)}</span></button>`;
}

/* 首次启动的主区：仓库不存在时，用户该看到「从哪开始」，而不是一个空列表。
   初始化走的是已有那条 repo 弹窗（data-act=initrepo），这里只负责把人送到门口。 */
function viewOnboarding(){
  return `<div class="onboard">
    <div class="ob-card">
      <div class="ob-mark">
        <svg viewBox="0 0 100 100" width="34" height="34" aria-hidden="true">
          <rect x="12.6" y="26.03" width="20" height="54" rx="1.5" fill="currentColor"/>
          <rect x="37.6" y="18.03" width="12" height="62" rx="1.5" fill="currentColor"/>
          <rect x="57.6" y="22.03" width="16" height="58" rx="1.5" fill="#E23D1B" transform="rotate(14 65.6 80.03)"/>
        </svg>
      </div>
      <h2>先建一个仓库</h2>
      <p class="ob-lead">仓库是 skill 的唯一副本：内容只存一份，工具目录用链接指回来。改一次，所有工具同时读到。</p>
      <ol class="ob-steps">
        <li><b>选个目录</b><span>空目录就行，也可以指向已经有 skill 的目录——不会清空里面的内容</span></li>
        <li><b>接入工具</b><span>建好仓库后选要接入的工具，skillm 会在它的目录里建链接</span></li>
        <li><b>放进 skill</b><span>从现有目录复制进来，或者直接新建一个</span></li>
      </ol>
      <div class="ob-actions">
        <button class="btn pri" data-act="initrepo">选择目录并初始化</button>
        <button class="btn" data-act="refresh">重新检测</button>
      </div>
      <div class="ob-cmd">命令行等价操作 <code>skillm repo init --path D:/skills</code></div>
    </div>
  </div>`;
}

function viewLibrary(){
  const list=filtered(),offN=DATA.filter(s=>!s.enabled).length,onN=DATA.length-offN;
  // 仓库筛选（全部 / 启用 / 停用）贴着结果数放，和右边的排序、视图切换同一条工具行。
  // 进到某个分组时三个都不选中——那时列表是按分组过滤的，标哪一个都在说谎。
  const fOn=f=>(!state.grp&&(state.flag||'')===f)?'on':'';
  const fseg=(label,count,f)=>`<button class="${fOn(f)}" data-page="library" data-flag="${f}"
      title="${f?`只看${label}`:'看全部 skill'}"><span>${label}</span><b>${count}</b></button>`;
  // 标题固定是「仓库」（进分组时换成组名）；启用/停用只是过滤列表，既不换标题，
  // 也不改副标题——否则同一页在三种筛选下读起来像三个不同的页面。当前筛选由
  // 工具行的分段控件和「N 个结果」交代。
  const title=state.grp?state.grp:'仓库';
  // 仓库首页也要对「谁没接入」负责：缺口数放在副标题里直接进矩阵。
  // 生效视图与矩阵不是两个孤立页面，它们是这条副标题的展开。
  const gapN=(state.eff?.summary?.notLoaded)||0;
  const sub=state.grp?`<span>${list.length} 个 skill</span>`
    :`<span>${DATA.length} 个 skill</span><span class="sep"></span><span>${GROUPS.length} 个分组</span><span class="sep"></span><span>${TOOLS.filter(t=>t.linked).length} 个工具读同一目录</span>`
      +(gapN?`<span class="sep"></span><button class="lnk" data-page="matrix" title="打开矩阵看是哪些格没亮">${gapN} 处未接入</button>`:'');
  return `<div class="phead"><div><h1>${esc(title)}</h1><div class="sub">${sub}</div></div>
    <div class="pactions">
      <button class="btn ${state.selectMode?'pri':''}" data-act="batchtoggle">批量选择${state.selected.size?` · ${state.selected.size}`:''}</button>
      <button class="btn" data-page="import"><svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M8 2.6v7.2M4.8 6.6L8 9.8l3.2-3.2M2.8 12.2v1.4h10.4v-1.4"/></svg>放入仓库</button>
      <button class="btn pri" data-page="tools"><svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M2.5 5.5h8a2 2 0 010 4h-8"/><path d="M5 3L2 5.5 5 8"/></svg>接入工具</button>
    </div></div>
  ${offN?`<div class="notice"><svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"><circle cx="8" cy="8" r="6"/><path d="M8 4.8v3.6M8 11h.01"/></svg>
    <span><b>${offN} 个</b>已停用，所有工具都读不到</span><span class="r"><button class="btn sm" data-flag="off" data-page="library">查看停用项</button></span></div>`:''}
  <div class="tbar"><span class="cnt"><b>${list.length}</b> 个结果</span>
    ${state.q?`<span class="qmatch">· 匹配 “${esc(state.q)}”</span>`:''}
    <select class="ctrl flagsel" id="flagSel" title="按状态筛选">
      ${state.grp?`<option value="__grp" selected>${esc(state.grp)} (${list.length})</option>`:''}
      <option value="" ${!state.grp&&!state.flag?'selected':''}>全部 (${DATA.length})</option>
      <option value="on" ${!state.grp&&state.flag==='on'?'selected':''}>启用 (${onN})</option>
      <option value="off" ${!state.grp&&state.flag==='off'?'selected':''}>停用 (${offN})</option></select>
    <div class="seg flagseg">${fseg('全部',DATA.length,'')}${fseg('启用',onN,'on')}${fseg('停用',offN,'off')}</div>
    <div class="right"><select class="ctrl sortsel" id="sortSel" title="排序">
      <option value="recent" ${state.sort==='recent'?'selected':''}>按最近加入</option>
      <option value="name" ${state.sort==='name'?'selected':''}>按名称</option></select>
      <div class="seg viewseg">
        <button class="${state.view==='grid'?'on':''}" data-view="grid" title="卡片" aria-label="卡片"><svg class="vico" width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="2.2" y="2.2" width="4.6" height="4.6" rx="1"/><rect x="9.2" y="2.2" width="4.6" height="4.6" rx="1"/><rect x="2.2" y="9.2" width="4.6" height="4.6" rx="1"/><rect x="9.2" y="9.2" width="4.6" height="4.6" rx="1"/></svg><span class="vtx">卡片</span></button>
        <button class="${state.view==='list'?'on':''}" data-view="list" title="列表" aria-label="列表"><svg class="vico" width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><path d="M2.8 4h10.4M2.8 8h10.4M2.8 12h10.4"/></svg><span class="vtx">列表</span></button>
        <button class="${state.view==='group'?'on':''}" data-view="group" title="按分组" aria-label="按分组"><svg class="vico" width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M8 2.4l5.6 2.9L8 8.2 2.4 5.3z"/><path d="M2.4 8.1L8 11l5.6-2.9M2.4 10.7L8 13.6l5.6-2.9"/></svg><span class="vtx">按分组</span></button>
      </div></div></div>
  ${list.length===0?`<div class="empty">${state.flag==='off'?'都启用着，没有停用的 skill。'
      :state.flag==='on'?'还没有启用的 skill。'
      :`没有匹配的 skill。换个关键词，或 <button class="btn sm" data-act="newskill">新建一个</button>`}</div>`
    :state.view==='grid'?`<div class="grid">${list.map(cardHTML).join('')}</div>`
    :state.view==='group'?(state.grp?groupContent(list):groupDecks(list))
    :`<div class="rows skrows"><div class="rowhead"><span></span><span>名称</span><span>说明</span><span>分组 · 标签</span><span>状态</span><span>加入</span></div>${list.map(rowHTML).join('')}</div>`}
  ${state.selectMode?`<div class="batchbar"><b>${state.selected.size} 个已选</b>
    <button class="btn sm" data-act="batchdo" data-op="bind">批量接入</button>
    <button class="btn sm" data-act="batchdo" data-op="unbind">批量断开</button>
    <button class="btn sm" data-act="batchdo" data-op="remove">移出仓库</button>
    <span class="spacer"></span><button class="btn sm ghost" data-act="batchend">退出选择</button></div>`:''}`;
}
/* 按分组：每个分组收成一叠卡片，正面是摘要；点开摊成弹层看成员。
   侧栏点进某个分组时（state.grp 有值）直接摊开这一组的内容，不再给一叠。 */
function groupDecks(list){
  const secs=[...GROUPS.map(g=>({name:g.name,color:safeColor(g.color),items:list.filter(s=>s.grp===g.name)})),
    {name:UNGROUPED,color:null,items:list.filter(s=>!s.grp)}]
    .filter(sec=>sec.name!==UNGROUPED||sec.items.length);
  return `<div class="decks">${secs.map(deckHTML).join('')}</div>`;
}
function deckHTML(sec){
  const items=sec.items,n=items.length,on=items.filter(s=>s.enabled).length;
  const recent=items.map(s=>String(s.addedAt||'')).sort().pop()||'';
  const peek=items.slice(0,3).map(s=>{const t=tint(s.id);
    return `<div class="dk-row"><i style="background:${t.bg};color:${t.fg}">${esc(s.id[0].toUpperCase())}</i><span>${esc(s.id)}</span></div>`;
  }).join('');
  const rest=n-3;
  const dot=sec.color?`background:${sec.color}`:'background:transparent;border:1px dashed var(--line-2)';
  // data-dropgrp 让整叠本身也是投放目标：拖进来的 skill 直接落进这个分组
  return `<button class="deck ${n?'':'empty'}" data-deck="${esc(sec.name)}" data-dropgrp="${esc(sec.name)}"
      style="--gc:${sec.color||'transparent'}" title="${n?`打开「${esc(sec.name)}」，看这 ${n} 个 skill`:`「${esc(sec.name)}」还是空的`}">
    <div class="deck-face">
      <div class="dk-head"><span class="dot" style="${dot}"></span><b>${esc(sec.name)}</b><span class="n">${n}</span></div>
      ${n?`<div class="dk-peek">${peek}${rest>0?`<div class="dk-row more">还有 ${rest} 个</div>`:''}</div>`
        :`<div class="dk-peek dk-peek-empty"><span>把 skill 拖到这叠上即可归类</span></div>`}
      <div class="dk-foot"><span>${n?`启用 ${on}<span style="opacity:.6"> / ${n}</span>`:'空分组'}</span>
        <span>${recent?`最近 ${esc(fmt(recent))}`:''}</span>
        <span class="go">摊开<svg width="10" height="10" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 3l5 5-5 5"/></svg></span></div>
    </div></button>`;
}
function groupContent(list){
  const name=state.grp;
  return list.length?`<div class="grid" data-dropgrp="${esc(name)}">${list.map(s=>cardHTML(s)).join('')}</div>`
    :`<div class="gempty" data-dropgrp="${esc(name)}">这个分组还是空的，把卡片拖到这里</div>`;
}

function viewTools(){
  const entries=REPORT.verify?.entries||[];
  const opts=DATA.map(s=>`<option value="${esc(s.id)}">${esc(s.id)}</option>`).join('');
  return `<div class="phead"><div><h1>接入工具</h1><div class="sub"><span>工具只读仓库，不持有副本</span></div></div>
    <div class="pactions"><button class="btn" data-act="refresh">刷新状态</button>
      <button class="btn pri" data-act="newtool">+ 添加工具</button></div></div>
    ${TOOLS.map(t=>{
      const ok=t.status==='detected';
      return `<div class="card flat" style="padding:16px;margin-bottom:10px">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        <span class="dot" style="width:9px;height:9px;border-radius:50%;background:${t.linked?'var(--accent-line)':(ok?'var(--warn)':'var(--line-2)')}"></span>
        <b style="font-size:13px">${esc(t.name)}</b>
        <span class="tag">${t.editable?'自定义':'内置'}</span>
        <span class="tag">${ok?(t.inUse?'有 skill':'空目录'):(t.status==='unsupported'?'配置无效':'未找到目录')}</span>
        ${t.linked?'<span class="tag">已接入</span>':''}
        <span style="margin-left:auto;font-size:11px;color:var(--ink-3)">${(t.method==='junction'||t.method==='symlink')?'链接 · 零副本':esc(t.method||'')}</span>
      </div>
      <div class="kv2" style="margin-top:10px"><span>目录</span><span class="mono">${esc(t.skillsDir||'未找到')}</span></div>
      ${ok?'':`<div class="cands">${t.candidates.map(c=>`<div class="cand">
        <span class="mono">${esc(c.dir)}</span>
        <span class="mini">${c.marker?'有 skill':c.exists?'空目录':esc(c.error||'不可用')}</span></div>`).join('')
        ||`<div class="ti">${esc(t.error||'没有候选目录')}</div>`}</div>`}
      <div style="display:flex;gap:8px;margin-top:10px;flex-wrap:wrap">
        ${ok&&opts?`<select class="ctrl" id="bindSkill_${t.id}" style="flex:1;min-width:140px">${opts}</select>
          <button class="btn pri sm" data-act="bind" data-tool="${t.id}">接入选中的 skill</button>`:''}
        <button class="btn sm" data-act="edittool" data-tid="${t.id}">${ok?'修正配置':'配置路径'}</button>
        <button class="btn sm danger" data-act="deltool" data-tid="${t.id}" title="${t.editable?'删除自定义适配器':'移除内置工具（可恢复）'}">${t.editable?'删除':'移除'}</button>
      </div>
    </div>`;}).join('')}
    <div class="h5" style="margin-top:18px">已移除的工具</div>
    ${(state.hidden||[]).length?`<div class="card flat" style="padding:14px 16px">
      ${state.hidden.map(h=>`<div class="kv2" style="padding:6px 0">
        <span>${esc(h.name||h.id)} <span class="tag">内置</span>${h.bindings?`<span class="mini">${h.bindings} 条投影</span>`:''}</span>
        <span><button class="btn sm" data-act="restoretool" data-tid="${esc(h.id)}">恢复</button></span>
      </div>`).join('')}
      <div class="ti" style="margin-top:6px">内置工具的定义随程序发布，无法物理删除；移除只是隐藏，随时可以恢复。</div>
    </div>`:`<div class="ghint">没有被移除的工具。</div>`}
    <div class="h5" style="margin-top:18px">当前投影</div>
    ${entries.length?`<div class="rows"><div class="rowhead"><span></span><span>skill</span><span>工具</span><span>链接</span><span>状态</span><span></span></div>
      ${entries.map(e=>`<div class="row"><span></span><span class="nm">${esc(e.skill)}</span><span class="ds">${esc(e.tool)}</span>
        <span class="mono ds" style="font-size:10px">${esc(e.path)}</span>
        <span class="mini" style="color:${e.status==='ok'?'var(--ok)':'var(--warn)'}">${e.status==='ok'?'生效':esc(e.status)}</span>
        <button class="btn sm" data-act="unbind" data-skill="${esc(e.skill)}" data-tool="${esc(e.tool)}">断开</button></div>`).join('')}</div>`
      :`<div class="empty">还没有接入。选一个 skill 点「接入」。</div>`}
    <div class="h5" style="margin-top:18px">适配器目录</div>
    <div class="card flat" style="padding:14px 16px">
      <div class="mono" style="font-size:11px;color:var(--ink-2);word-break:break-all">${esc(state.adapterDir||'—')}</div>
      <div class="ti" style="margin-top:6px">工具适配器是数据，不是代码：一个 JSON 就是一个工具。用上面的「添加工具」填表单，或把 JSON 放进这个目录后点「刷新状态」。同 id 的自定义文件会覆盖内置版本。</div>
    </div>`;
}

/* ---------------- 刷新仓库：排查工具目录里还没入库的 skill ----------------
   下载来的 skill 落在工具目录里（下载器不认识「仓库投影」这回事），所以仓库
   可能根本没有它，也可能各有一份。刷新只读：把每个已探测工具目录里不属于仓库
   的 skill 收成一张表——谁、来自哪个工具、两边差在哪个文件。纳入是显式动作，
   走 skill.add 同一套协议：预演 → 备份/检查点 → 移动 → 就地建回投影。

   core 有 `intake scan` 时一次拿聚合结果；0.3 的 core 只有 `tool scan --tool`，
   就退回逐工具扫描、在这里合并——两条路的结果形状一致，界面不用分叉。 */
const INTAKE_LABEL={new:'未入库',diff:'同名不同版',same:'内容相同',managed:'已纳管',blocked:'不可纳入'};
const INTAKE_RANK={new:0,diff:1,same:2,blocked:3,managed:4};
const samePath=(a,b)=>{
  const f=s=>String(s||'').replace(/[\\/]+/g,'/').replace(/\/$/,'').toLowerCase();
  return !!f(a)&&f(a)===f(b);
};

// 一条工具目录条目 → 判定。顺序要紧：链接先判（链接不能搬），再看仓库有没有同名。
// 链接指向的是「仓库里的同名目录」，不是仓库根：拿根去比会把每条正常投影都判成
// 「不可纳入」（旧 core 回退路径踩过这个）。
function intakeVerdict(it,repo){
  if(it.junction)return (it.target&&samePath(it.target,repo+'/'+it.name))?'managed':'blocked';
  if(it.inRepo)return (it.diff&&it.diff.same)?'same':'diff';
  return 'new';
}

// 同一个 skill 出现在多个工具目录时合并成一行：真目录才是要搬进仓库的那份，
// 链接那份纳管后会指向同一处，所以只记「这个工具也有它」。
function mergeIntake(acc,items,toolID,toolName){
  for(const it of items||[]){
    const key=String(it.name||'').toLowerCase();if(!key)continue;
    let row=acc.get(key);
    if(!row){
      row={name:it.name,path:it.path,repoPath:it.repoPath||'',inRepo:!!it.inRepo,
        junction:!!it.junction,target:it.target||'',diff:it.diff||null,
        tools:[],toolNames:[],hasLink:false};
      acc.set(key,row);
    }
    if(!row.tools.includes(toolID))row.tools.push(toolID);
    if(toolName&&!row.toolNames.includes(toolName))row.toolNames.push(toolName);
    if(it.junction){row.hasLink=true;continue;}
    row.path=it.path;row.inRepo=!!it.inRepo;row.repoPath=it.repoPath||row.repoPath;
    row.diff=it.diff||row.diff;row.junction=false;row.target='';
  }
  return acc;
}

async function intakeScan(quiet){
  if(state.intakeBusy)return;
  state.intakeBusy=true;
  const btn=$('#intakeBtn');if(btn)btn.classList.add('busy');
  if(!quiet)render();
  const repo=(state.repo&&state.repo.path)||'';
  const ids=TOOLS.filter(t=>t.status==='detected').map(t=>t.id);
  const acc=new Map();const failed=[];
  let tools=0,fromCore=false;
  const agg=await safeApi(['intake','scan']);
  if(agg.ok&&agg.data&&Array.isArray(agg.data.rows)){
    fromCore=true;tools=(agg.data.summary&&agg.data.summary.tools)||ids.length;
    for(const r of agg.data.rows){
      acc.set(String(r.name||'').toLowerCase(),{
        name:r.name,path:r.path,repoPath:r.repoPath||'',inRepo:!!r.inRepo,
        verdict:r.verdict||'new',
        junction:!!r.junction,target:r.target||'',diff:r.diff||null,
        tools:r.tools||[],toolNames:r.toolNames||[],hasLink:!!r.junction});
    }
  }else{
    for(const id of ids){
      const r=await safeApi(['tool','scan','--tool',id]);
      const name=((TOOLS.find(t=>t.id===id)||{}).name)||id;
      if(!r.ok){failed.push(name);continue;}
      tools++;mergeIntake(acc,(r.data||{}).items||[],id,name);
    }
  }
  // 判定只有一份权威：core 给了就用 core 的（同一套规则也喂给 CLI），
  // 只有回退到逐工具扫描时这里才算一遍。
  let rows=[...acc.values()];
  if(!fromCore)rows=rows.map(r=>{r.verdict=intakeVerdict(r,repo);return r;});
  rows=rows.sort((a,b)=>(INTAKE_RANK[a.verdict]-INTAKE_RANK[b.verdict])||a.name.localeCompare(b.name));
  const count=v=>rows.filter(r=>r.verdict===v).length;
  state.intake={rows,tools,failed,fromCore,at:Date.now(),
    summary:{rows:rows.length,new:count('new'),diff:count('diff'),same:count('same'),
      managed:count('managed'),blocked:count('blocked'),
      actionable:count('new')+count('diff')}};
  // 选中项只保留还存在的行；第一次扫描默认勾上「未入库」——那些是仓库里真没有的。
  const alive=new Set(rows.map(r=>r.path));
  state.intakeSel=new Set([...state.intakeSel].filter(p=>alive.has(p)));
  if(!state.intakeSel.size)rows.filter(r=>r.verdict==='new').forEach(r=>state.intakeSel.add(r.path));
  state.intakeBusy=false;
  if(btn)btn.classList.remove('busy');
  paintIntakeBadge();
  // 清单开着的时候扫完必须重画：首屏那次静默扫描和「点刷新」会撞在一起，
  // 点击被 busy 挡住直接返回，结果只在后台写完 state 而界面停在「正在排查…」。
  if(state.intakeOpen)render();
}

function paintIntakeBadge(){
  const el=$('#intakeN');if(!el)return;
  const n=(state.intake&&state.intake.summary&&state.intake.summary.actionable)||0;
  el.hidden=n<=0;el.textContent=n>99?'99+':String(n);
  const btn=$('#intakeBtn');
  if(btn)btn.title=n?`刷新：工具目录里还有 ${n} 个 skill 没入库`:'刷新：排查工具目录里还没入库的 skill';
}

function intakeRow(r){
  const pick=state.intakeSel.has(r.path);
  const canPick=r.verdict==='new'||r.verdict==='diff'||r.verdict==='same';
  const d=r.diff;
  // 计数和说明分两行：都塞进 .sdiff 的 flex 里，说明会被挤成一个孤零零的
  // 片段，中文长句换行后行距像两段（截图里就是这个样子）。
  let stat='',desc='';
  if(r.verdict==='diff'&&d){
    stat=`<div class="sdiff">仓库同名版对比：<b class="add">+${d.added}</b><b class="del">−${d.removed}</b><b class="mod">~${d.changed}</b>
      ${d.files&&d.files.length?`<span class="sf">${d.files.slice(0,4).map(f=>esc(f)).join(' · ')}</span>`:''}</div>`;
    desc='纳入＝用工具目录这份更新仓库，旧版移入备份区';
  }else if(r.verdict==='diff'){
    desc='读不到两边内容，无法比较；纳入会以工具目录这份为准';
  }else if(r.verdict==='same'){
    desc='两边内容一致：纳入只把工具目录那份换成链接，内容不动';
  }else if(r.verdict==='new'){
    desc=`仓库里没有它：纳入后移进仓库，${(r.toolNames||[]).join(' / ')||'该工具'} 目录就地变链接`;
  }else if(r.verdict==='blocked'){
    desc=`这份是链接（指向 ${r.target||'别处'}），不搬；要纳管先处理那条链接`;
  }else{
    desc='已经是仓库的投影，不用处理';
  }
  return `<div class="sitem${r.verdict==='managed'?' skipped':''}">
    <div class="simp">
      ${canPick?`<input type="checkbox" class="pick" data-act="intakepick" data-path="${esc(r.path)}" ${pick?'checked':''} aria-label="选择 ${esc(r.name)}">`:'<span class="pick" style="width:13px"></span>'}
      <span class="snm">${esc(r.name)}</span>
      <span class="tag${r.verdict==='new'||r.verdict==='diff'?' warn':''}">${INTAKE_LABEL[r.verdict]}</span>
      ${(r.toolNames||[]).map(n=>`<span class="tag">${esc(n)}</span>`).join('')}</div>
    <div class="smeta">${esc(r.path)}</div>${stat}
    <div class="ti" style="margin-top:1px">${esc(desc)}</div></div>`;
}

function viewIntake(){
  const d=state.intake;
  if(!d)return `<div class="sheet"><div class="sh"><b>刷新仓库</b><button data-act="intakeclose">×</button></div>
    <div class="sb"><div class="ti">正在排查所有工具目录…</div></div></div>`;
  const s=d.summary||{},picked=state.intakeSel.size;
  // 标题写的是「N 项未入库」，列表就不能把已纳管的正常行也铺出来——两边数字
  // 对不上时用户只会怀疑功能坏了（0 项未入库下面还挂 5 条，就是这种情况）。
  // 未入库/不可纳入直接列；已纳管默认折起来，只留一行计数可以展开核对。
  const rows=d.rows||[];
  const todo=rows.filter(r=>r.verdict!=='managed'),mgd=rows.filter(r=>r.verdict==='managed');
  const head=`<div class="sh"><b>刷新仓库 · ${state.intakeBusy?'排查中…':`${s.actionable||0} 项未入库`}</b><button data-act="intakeclose">×</button></div>`;
  const foot=`<div class="sf"><button class="btn" data-act="intakeclose">关闭</button>
      <button class="btn ghost" data-act="intakerescan" ${state.intakeBusy?'disabled':''}>重新排查</button>
      <button class="btn ghost" data-act="intakepickall" ${todo.some(r=>r.verdict==='new')?'':'disabled'}>${picked?'全不选':'全选待纳入'}</button>
      <button class="btn pri" data-act="intakeadopt" ${picked&&!state.intakeBusy?'':'disabled'}>纳入选中${picked?` · ${picked}`:''}</button></div>`;
  return `<div class="sheet wide">${head}
    <div class="sb">
      <div class="ti">排查了 ${d.tools||0} 个工具目录${d.fromCore?'':'（逐工具扫描后合并）'}${d.failed&&d.failed.length?`，${esc(d.failed.join('、'))} 读不到`:''}。
        ${todo.length?'清单只读：不点「纳入选中」不会动任何目录。':'这些目录里没有需要搬进仓库的东西。'}</div>
      <div class="ghint" style="margin:10px 0 4px">新增 ${s.new||0} · 同名不同版 ${s.diff||0} · 内容相同 ${s.same||0} · 已纳管 ${s.managed||mgd.length}${s.blocked?` · 不可纳入 ${s.blocked}`:''}</div>
      ${todo.length?`<div>${todo.map(intakeRow).join('')}</div>`
        :`<div class="empty">所有工具目录都已经是仓库的投影：没有需要入库的 skill。</div>`}
      ${mgd.length?`<button class="mgdtoggle${state.intakeManaged?' open':''}" data-act="intakemgd" aria-expanded="${state.intakeManaged?'true':'false'}">
          <span class="cv"></span>已纳管 ${mgd.length} 条 · 工具目录里就是仓库的投影，不需要处理</button>
        ${state.intakeManaged?`<div class="mgdlist">${mgd.map(intakeRow).join('')}</div>`:''}`:''}
    </div>${foot}</div>`;
}

function viewImport(){
  const pending=(state.intake&&state.intake.summary&&state.intake.summary.actionable)||0;
  return `<div class="phead"><div><h1>放入仓库</h1><div class="sub"><span>一份内容，所有工具共用</span></div></div></div>
  <div class="grid cols3">
    <div class="card flat" style="padding:18px"><div class="tt"><div class="nm">文件夹导入</div>
      <div class="ti">把一个现成的 skill 文件夹放进仓库</div></div>
      <input class="ctrl" id="impPath" placeholder="D:/path/to/skill" style="width:100%;margin-top:12px;padding:8px">
      <input class="ctrl" id="impAs" placeholder="名称（可选，留空用文件夹名）" style="width:100%;margin-top:8px;padding:8px">
      <div class="seg" style="margin-top:10px">
        <button class="${state.impMode!=='move'?'on':''}" data-act="impmode" data-mode="copy">复制</button>
        <button class="${state.impMode==='move'?'on':''}" data-act="impmode" data-mode="move">移动</button>
      </div>
      <div class="ti" style="margin-top:6px">${state.impMode==='move'?'源目录被移到仓库，只留一份内容；若它就在某个工具目录里，会就地留下链接':'源目录保留不动，仓库拿到一份内容快照（两处各一份）'}</div>
      <button class="btn pri sm" style="margin-top:10px" data-act="addfolder">预演放入</button></div>
    <div class="card flat" style="padding:18px"><div class="tt"><div class="nm">从 Git 克隆</div>
      <div class="ti">浅克隆到仓库，记录来源 commit 供上游比较</div></div>
      <input class="ctrl" id="gitUrl" placeholder="https://… 或 D:/path/to/repo.git" style="width:100%;margin-top:12px;padding:8px">
      <input class="ctrl" id="gitAs" placeholder="名称（可选）" style="width:100%;margin-top:8px;padding:8px">
      <input class="ctrl" id="gitRef" placeholder="分支 / 标签（可选）" style="width:100%;margin-top:8px;padding:8px">
      <button class="btn sm" style="margin-top:10px" data-act="addgit">预演克隆</button></div>
    <div class="card flat" style="padding:18px"><div class="tt"><div class="nm">手工新建</div>
      <div class="ti">生成一个带合法 frontmatter 的 SKILL.md</div></div>
      <input class="ctrl" id="newName" placeholder="skill 名称" style="width:100%;margin-top:12px;padding:8px">
      <input class="ctrl" id="newDesc" placeholder="一句话说明何时使用" style="width:100%;margin-top:8px;padding:8px">
      <button class="btn sm" style="margin-top:10px" data-act="newskill">新建</button></div>
  </div>
  <div class="h5" style="margin-top:20px">从工具目录收编</div>
  <div class="card flat" style="padding:18px">
    <div class="ti">下载来的 skill 通常直接落在某个工具的技能目录里，仓库还不知道它们。
      刷新只读排查每个工具目录：列出未入库的条目、来自哪个工具、与仓库同名版差在哪些文件；
      勾选后纳入＝移进仓库并在原目录就地建回链接（先预演，再备份/写检查点）。</div>
    <button class="btn pri sm" style="margin-top:10px" data-act="intake">刷新排查${pending?` · ${pending} 项未入库`:''}</button>
  </div>`;
}

function viewDoctor(){
  const v=REPORT.verify||{},repo=state.repo||{};
  const checks=REPORT.checks||[];
  const errs=checks.filter(c=>c.level==='error').length;
  const warns=checks.length-errs;
  return `<div class="phead"><div><h1>体检</h1><div class="sub"><span>账本 vs 磁盘双向核对 · 元数据 vs 目录 · 工具目录外部条目 · frontmatter</span></div></div>
    <div class="pactions"><button class="btn" data-act="refresh">重新体检</button></div></div>
    <div class="grid cols3">
      <div class="card flat" style="padding:18px"><div class="ti">仓库</div><div style="font-size:26px;font-weight:600;margin-top:6px">${repo.skillCount||0}</div><div class="ti">个 skill · ${((repo.bytes||0)/1024).toFixed(0)} KB</div></div>
      <div class="card flat" style="padding:18px"><div class="ti">生效投影</div><div style="font-size:26px;font-weight:600;margin-top:6px;color:var(--ok)">${v.ok||0}</div><div class="ti">共 ${v.total||0} 条链接</div></div>
      <div class="card flat" style="padding:18px"><div class="ti">待处理</div><div style="font-size:26px;font-weight:600;margin-top:6px;color:${(REPORT.issues||0)?'var(--warn)':'var(--ink-1)'}">${REPORT.issues||0}</div><div class="ti">${errs} 项会让工具读不到 · ${warns} 项卫生问题</div></div>
    </div>
    <div class="h5" style="margin-top:20px">体检项<span style="font-weight:400;color:var(--ink-3)">　元数据有而目录缺失 / 孤儿目录 / 外部条目 / frontmatter</span></div>
    ${checks.length?`<div class="rows"><div class="rowhead"><span></span><span>类型</span><span>目标</span><span>级别</span><span>说明</span><span></span></div>
      ${checks.map(c=>`<div class="row"><span class="dot" style="background:${c.level==='error'?'var(--warn)':'var(--line-2)'}"></span>
        <span class="nm">${esc(c.code)}</span>
        <span class="mono ds" style="font-size:10px;word-break:break-all">${esc(c.target||'—')}${c.tool?` · ${esc(c.tool)}`:''}</span>
        <span class="mini" style="color:${c.level==='error'?'var(--warn)':'var(--ink-3)'}">${c.level==='error'?'阻塞':'提示'}</span>
        <span class="ds">${esc(c.msg)}${c.hint?`<br><span class="ti">${esc(c.hint)}</span>`:''}</span><span></span></div>`).join('')}</div>`
      :`<div class="ghint">没有发现问题：元数据与目录一致，工具目录里没有外部条目，frontmatter 全部合法。</div>`}
    <div class="h5" style="margin-top:20px">账本条目</div>
    ${(v.entries||[]).length?`<div class="rows"><div class="rowhead"><span></span><span>skill</span><span>工具</span><span>状态</span><span>原因</span><span></span></div>
      ${v.entries.map(e=>`<div class="row"><span></span><span class="nm">${esc(e.skill)}</span><span class="ds">${esc(e.tool)}</span>
        <span class="mini" style="color:${e.status==='ok'?'var(--ok)':'var(--warn)'}">${e.status}</span>
        <span class="ds">${esc(e.reason||'—')}</span><span></span></div>`).join('')}</div>`
      :`<div class="empty">账本为空。去「接入工具」建立第一条链接。</div>`}`;
}


/* 生效视图：工具此刻真正会加载什么。
   判定只用能证明的事实——目录里有这个条目、链接还通、SKILL.md 能按适配器的规则解析。
   适配器没有优先级模型，所以不猜「同名谁遮蔽谁」，也只扫描它声明的那一个生效目录。 */
function effToolCur(){
  const list=(state.eff?.tools)||[];
  return list.find(t=>t.tool===state.effTool)||list.find(t=>t.status==='detected')||list[0]||null;
}
const EFF_LABEL={effective:'生效',broken:'读不到',foreign:'外部'};
const EFF_COLOR={effective:'var(--ok)',broken:'var(--warn)',foreign:'var(--ink-3)'};

function viewEffective(){
  const eff=state.eff||{tools:[],repoReady:true};
  const list=eff.tools||[];
  const t=effToolCur();
  const head=`<div class="phead"><div><h1>生效视图</h1>
    <div class="sub"><span>工具此刻真正会加载什么</span><span class="sep"></span><span>只看适配器声明的那一个目录，不猜遮蔽</span></div></div>
    <div class="pactions"><button class="btn" data-act="refresh">刷新</button></div></div>`;
  const notice=eff.repoReady?'':`<div class="notice"><svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"><circle cx="8" cy="8" r="6"/><path d="M8 4.8v3.6M8 11h.01"/></svg>
    <span>${esc(eff.notice||'仓库不可用')}</span><span class="r"><button class="btn sm" data-act="initrepo">初始化仓库</button></span></div>`;
  if(!list.length)return head+notice+`<div class="empty">还没有任何适配器。到「接入工具」添加一个。</div>`;
  const detected=list.filter(x=>x.status==='detected'), rest=list.filter(x=>x.status!=='detected');
  // 未安装的工具加载不了任何东西。十一个适配器之后，逐个占一个 tab 会把真正在用的
  // 三个挤到后面，所以只给「探测到目录」的工具留 tab，其余用一行名字带过——
  // 点名字仍能翻到它的说明页，信息不丢，只是不占主位。
  const tabList=detected.length?detected:list;
  const tabs=tabList.length>1?`<div class="seg${tabList.length>6?' wrap':''}" style="margin-bottom:14px">${tabList.map(x=>
    `<button class="${t&&x.tool===t.tool?'on':''}" data-efftool="${esc(x.tool)}">${esc(x.name||x.tool)}${x.status==='detected'?` · ${x.counts.effective}`:''}</button>`).join('')}</div>`:'';
  const restLine=rest.length&&detected.length?`<div class="ti" style="margin:-4px 0 14px">另有 ${rest.length} 个适配器已声明、但本机没有技能目录：${rest.map(x=>
    `<button class="lnk" data-efftool="${esc(x.tool)}">${esc(x.name||x.tool)}</button>`).join('、')}</div>`:'';
  if(!t)return head+notice+tabs+restLine;
  if(t.status!=='detected'){
    return head+notice+tabs+restLine+`<div class="card flat" style="padding:18px">
      <div class="kv2"><span>${esc(t.name||t.tool)}</span><span>${t.status==='unsupported'?'配置无效':'未找到技能目录'}</span></div>
      ${(t.dirs||[]).map(d=>`<div class="cand"><span class="mono">${esc(d.dir)}</span><span class="mini">${d.exists?'目录存在':'目录不存在'}${d.error?' · '+esc(d.error):''}</span></div>`).join('')}
      ${t.error?`<div class="ti" style="margin-top:8px">${esc(t.error)}</div>`:''}
      <button class="btn sm" style="margin-top:10px" data-page="tools">配置路径</button></div>`;
  }

  const c=t.counts||{};
  // 数字先行：进页面先看到「会加载几个、坏几个、外部几个」，再决定要不要翻表。
  // 数字本身就是筛选器——点一下只剩那一类，别让用户自己在几十行里找。
  const f=state.effFilter||'all';
  const stat=(k,n,label,tone)=>`<button class="stat${f===k?' on':''}" data-efffilter="${k}">
    <b class="${tone||''}">${n}</b><span>${label}</span></button>`;
  const stats=`<div class="statbar">
    ${stat('all',c.visible||0,'全部')}
    ${stat('effective',c.effective||0,'会加载','ok')}
    ${stat('broken',c.broken||0,'读不到',c.broken?'warn':'')}
    ${stat('foreign',c.foreign||0,'外部内容')}
    <span class="statnote">另有 ${c.notLoaded||0} 个仓库里有、这个工具读不到，见下表</span>
  </div>`;
  const dirs=(t.dirs||[]).filter(d=>d.note||d.readers);
  const dirLine=`<div class="dirline"><span class="k">扫描目录</span>
    <span class="mono v">${esc(t.skillsDir||'—')}</span>
    ${dirs.map(d=>`<span class="dn">${esc(d.note||(d.readers.join('、')+' 也会读到'))}</span>`).join('')}</div>`;

  // 适配器的事实不留给用户猜：读多深、按什么去重、谁压谁、怎么停用、有没有实测过。
  // 这些是「配置依据」而不是「结论」，收进可展开的一行；但声明了没落实的项必须
  // 在收起状态就能看见条数——否则页面看起来比实际完整。
  const PNAME={enterprise:'企业',user:'个人',project:'项目'};
  const facts=[
    `扫描深度 ${t.maxDepth||1}`,
    (t.dedupeKey==='name'?'按名称去重':'按路径去重'),
    `优先级 ${(t.precedence||[]).map(p=>PNAME[p]||p).join(' › ')||'—'}`,
    `部署 ${(t.modes||['junction']).join(' / ')}`,
    t.disableMode==='config'?'单点禁用：写工具配置':(t.disableMode==='unsupported'?'无单点禁用':'单点禁用：移除投影'),
    t.verified?.tool?`已实测加载 ${t.verified.tool}`:(t.verified?.adapter?'扫描已实测·加载未实测':'未实测')
  ].join(' · ');
  const dn=(t.deferred||[]).length;
  const factbox=`<details class="factbox${dn?' wr':''}">
    <summary><svg class="caret" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M6.4 4.6l3.4 3.4-3.4 3.4"/></svg>
      <span class="fb-k">适配器声明</span><span class="fb-v">${esc(facts)}</span>
      ${dn?`<span class="fb-w">本版本未落实 ${dn} 项</span>`:''}</summary>
    <div class="fb-body">
      ${dn?`<div class="dnote"><b>本版本未落实</b>${(t.deferred||[]).map(x=>`<div>· ${esc(x)}</div>`).join('')}</div>`:''}
      ${t.verified?.note?`<div class="ti" style="margin-top:8px">适配器说明：${esc(t.verified.note)}</div>`:''}
    </div></details>`;

  const all=t.entries||[];
  const entries=all.filter(en=>f==='all'||en.status===f);
  const rows=entries.map(en=>{
    const col=EFF_COLOR[en.status]||'var(--ink-3)';
    const evidence=en.target?('→ '+en.target):en.path;
    const note=en.reason||en.warn||(en.managed?'仓库内容 · 零副本':(en.status==='foreign'?'不受 skillm 管理':''));
    const act=en.managed&&en.status!=='effective'
      ?`<button class="btn sm" data-act="unbind" data-skill="${esc(en.skill)}" data-tool="${esc(t.tool)}">断开</button>`:'';
    return `<div class="row"><span class="dot" style="width:7px;height:7px;border-radius:50%;background:${col}"></span>
      <span class="nm">${esc(en.skill)}</span>
      <span class="mini" style="color:${col}">${EFF_LABEL[en.status]||esc(en.status)}</span>
      <span class="mono ds" style="font-size:10px" title="${esc(evidence)}">${esc(evidence)}</span>
      <span class="ds" title="${esc(note)}">${esc(note)}</span>
      <span>${act}</span></div>`;
  }).join('');

  const gaps=(t.notLoaded||[]).map(g=>`<div class="row">
    <span class="dot" style="width:7px;height:7px;border-radius:50%;background:var(--line-2)"></span>
    <span class="nm">${esc(g.skill)}</span>
    <span class="ds">${esc(g.reason)}</span>
    <span class="ti">${esc(g.hint||'')}</span>
    <span><button class="btn sm" data-act="bindgap" data-skill="${esc(g.skill)}" data-tool="${esc(t.tool)}">接入</button></span></div>`).join('');

  const emptyHint={effective:'这个工具一个都没加载到：仓库里的 skill 还没接进来。',
    broken:'没有读不到的条目：目录里的每个条目都能解析。',
    foreign:'没有外部内容：目录里的条目都来自仓库。',
    all:'这个目录里还没有 skill。用下面的「接入」把仓库里的接进来。'}[f]||'这一类是空的。';

  return head+notice+tabs+restLine+stats+dirLine+factbox+
    `<div class="h5" style="margin-top:18px">工具目录里有什么<span>${all.length} 个条目${f==='all'?'':`，${entries.length} 个符合当前筛选`}</span></div>`+
    (rows?`<div class="rows eff"><div class="rowhead"><span></span><span>skill</span><span>状态</span><span>依据</span><span>说明</span><span></span></div>${rows}</div>`
      :`<div class="empty">${emptyHint}</div>`)+
    `<div class="h5" style="margin-top:18px">仓库里有、这个工具读不到<span>${(t.notLoaded||[]).length} 个</span></div>`+
    (gaps?`<div class="rows gaps"><div class="rowhead"><span></span><span>skill</span><span>原因</span><span>怎么办</span><span></span></div>${gaps}</div>`
      :`<div class="ghint">${eff.repoReady?'没有缺口：仓库里启用的 skill 都已接入这个工具。':'仓库不可用，无法判断哪些 skill 还没接入。'}</div>`);
}

/* 矩阵：行是 skill，列是工具。它不重新扫描——数据来自与生效视图同一次的
   effective 结果，只是换个切法，所以两个页面不会互相打架。 */
const MX_CELL={
  effective:{label:'生效',color:'var(--ok)'},
  broken:{label:'读不到',color:'var(--warn)'},
  foreign:{label:'外部',color:'var(--ink-3)'},
  missing:{label:'未接入',color:'var(--line-2)'},
  disabled:{label:'停用',color:'var(--line-2)'},
  untracked:{label:'账本有·目录无',color:'var(--warn)'},
  unknown:{label:'—',color:'var(--line-2)'}
};

function viewMatrix(){
  const mx=state.mx||{tools:[],rows:[]};
  const tools=mx.tools||[], rows=mx.rows||[];
  const head=`<div class="phead"><div><h1>矩阵</h1>
    <div class="sub"><span>skill × 工具</span><span class="sep"></span><span>一格一答：生效、读不到、外部、未接入、停用</span></div></div>
    <div class="pactions"><button class="btn" data-act="refresh">刷新</button></div></div>`;
  const notice=mx.repoReady?'':`<div class="notice"><svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"><circle cx="8" cy="8" r="6"/><path d="M8 4.8v3.6M8 11h.01"/></svg>
    <span>${esc(mx.notice||'仓库不可用')}</span><span class="r"><button class="btn sm" data-act="initrepo">初始化仓库</button></span></div>`;
  if(!tools.length)return head+notice+`<div class="empty">还没有任何适配器。到「接入工具」添加一个。</div>`;
  if(!rows.length)return head+notice+`<div class="empty">矩阵还是空的。仓库里放一个 skill，或让工具目录里有内容，再回来看。</div>`;

  // 表头那行小字只回答「这个工具的接入验证到哪一步」：
  // verified 是「我们的扫描逻辑跑通过」，toolTested 才是「真实工具真的加载了」。
  // 两者混成一个「已实测」就是在替工具打包票，所以分成三档，title 里说明白。
  const mthOf=t=>{
    if(!t.detected)return {cls:'off',txt:'未安装',tip:'这台机器上没探测到这个工具'};
    if(t.toolTested)return {cls:'ok',txt:'已实测',tip:`${t.toolTested} 实测加载通过`};
    if(t.verified)return {cls:'plain',txt:'未实测',tip:'扫描与投影逻辑已验证，真实工具是否加载没有实测过'};
    return {cls:'plain',txt:'未验证',tip:'适配器未经验证，接入时会给出提示'};
  };
  // 列头可点：矩阵回答「谁没亮」，点进去才回答「为什么没亮」。整列头做成跳转，
  // 比在格子里藏一堆小链接干净。
  const headCells=tools.map(t=>{
    const m=mthOf(t);
    return `<th class="${t.detected?'':'mxoff'} mxh" data-mxtool="${esc(t.id)}" title="${esc((t.name||t.id)+'：点开这个工具的生效视图')}">
      <div class="mxth">${esc(t.name||t.id)}</div>
      <div class="mth ${m.cls}" title="${esc(m.tip)}">${m.txt}</div>
    </th>`;
  }).join('');
  const body=rows.map(r=>{
    const cells=tools.map((t,i)=>{
      const st=r.cells[i]||'unknown', meta=MX_CELL[st]||MX_CELL.unknown;
      const note=(r.notes||[])[i]||'';
      // 未接入且仓库里启用着：这一格是可以直接动手的
      const act=(st==='missing'&&r.enabled&&t.detected)
        ?`<button class="mxact" data-act="bindcell" data-skill="${esc(r.skill)}" data-tool="${esc(t.id)}">接入</button>`:'';
      return `<td class="mxcell${t.detected?'':' mxoff'}"><span class="mxdot" style="background:${meta.color}"></span><span class="mxl" title="${esc(note||meta.label)}">${meta.label}</span>${act}</td>`;
    }).join('');
    const flags=[];
    if(r.group)flags.push(`<span class="mxg">${esc(r.group)}</span>`);
    if(!r.inRepo)flags.push('<span class="mini">只在工具目录</span>');
    else if(!r.enabled)flags.push('<span class="mini">仓库内停用</span>');
    return `<tr><td class="mxname"><span class="nm">${esc(r.skill)}</span>${flags.join('')}</td>${cells}</tr>`;
  }).join('');

  // 摘要：先给结论，再给表。数字不参与筛选（矩阵的筛选维度是工具，不是状态），
  // 所以做成只读的计数片，不做成按钮——看起来能点的东西点了没反应最伤。
  const tally={effective:0,broken:0,foreign:0,missing:0,disabled:0,untracked:0};
  rows.forEach(r=>(r.cells||[]).forEach(k=>{if(tally[k]!==undefined)tally[k]++;}));
  const live=tools.filter(t=>t.detected).length;
  const sumChip=(n,label,tone)=>`<span class="stat ro"><b class="${tone||''}">${n}</b><span>${label}</span></span>`;
  // 行数会大于仓库里的 skill 数：只在某个工具目录里存在的条目也占一行（那正是
  // 要暴露的重复）。差多少必须写出来，否则「19」和侧栏的「13」看着像两套账。
  const onlyTool=rows.filter(r=>!r.inRepo).length;
  const summary=`<div class="statbar">
    ${sumChip(rows.length,'行'+(onlyTool?`，含 ${onlyTool} 个只在工具目录`:''))}
    ${sumChip(tools.length,'个工具，'+live+' 个已安装')}
    ${sumChip(tally.effective,'格生效','ok')}
    ${sumChip(tally.broken,'格读不到',tally.broken?'warn':'')}
    ${sumChip(tally.missing,'格未接入')}
    ${sumChip(tally.foreign,'格外部')}
    <span class="statnote">一个格 = 一个 skill 在一个工具里的状态</span>
  </div>`;

  const legend=Object.keys(MX_CELL).filter(k=>k!=='unknown'&&k!=='untracked').map(k=>
    `<span class="mxlg"><span class="mxdot" style="background:${MX_CELL[k].color}"></span>${MX_CELL[k].label}</span>`).join('');

  return head+notice+summary+
    `<div class="mxwrap"><table class="mtx"><thead><tr><th class="mxcorner">skill</th>${headCells}</tr></thead><tbody>${body}</tbody></table></div>`+
    `<div class="mxlegend">${legend}<span class="mxlg nar">未安装的工具仍占一列：这个 skill 没在那里，也是一条信息</span></div>`;
}

function viewHistory(){
  const at=t=>{const s=String(t||'—');return s.includes('T')?s.slice(5,16).replace('T',' '):s;};
  return `<div class="phead"><div><h1>检查点</h1><div class="sub"><span>每次写盘前的状态快照 · 可看差异、可恢复</span></div></div>
    <div class="pactions"><button class="btn" data-act="refresh">刷新</button></div></div>
    ${CPS.length?`<div class="rows hist"><div class="rowhead"><span></span><span>时间</span><span>说明</span><span>类型</span><span>操作数</span><span></span></div>
      ${CPS.map(c=>`<div class="row"><span class="dot" style="background:${c.restoredFrom?'var(--accent)':'var(--line-2)'}"></span>
        <span class="mono">${esc(at(c.at))}</span><span class="nm">${esc(c.summary)}</span>
        <span class="mini">${esc(c.action||'—')}</span><span class="mini">${c.ops}</span>
        <button class="btn sm" data-cp="${esc(c.id)}">看差异</button></div>`).join('')}</div>`
      :`<div class="empty">还没有检查点。接入、断开、移出 skill，或用工具目录里的版本替换同名 skill 后会自动生成。</div>`}`;
}
async function viewDrawer(){
  const s=DATA.find(x=>x.id===state.sel);
  if(!s)return '';
  let detail=null;
  try{detail=(await api(['skill','show',s.id])).data;}catch(e){}
  const tabs=[['over','概览'],['files','文件'],['ver','版本'],['compat','兼容性']];
  let body='';
  if(state.tab==='over'){
    body=`<div class="kv"><span>名称</span><b>${esc(s.id)}</b></div>
      <div class="kv kvdesc"><span>说明</span><span>${esc(s.desc)}</span></div>
      <div class="kv"><span>分组</span><span>${esc(s.grp||UNGROUPED)}</span></div>
      <div class="kv"><span>来源</span><span>${esc(s.source||'')}${s.from?` · ${esc(s.from)}`:''}</span></div>
      <div class="kv"><span>加入</span><span>${esc(s.addedAt||'')}</span></div>
      <div class="kv"><span>接入</span><span>${s.bindings.length?s.bindings.map(x=>esc(x)).join('、'):'未接入'}</span></div>
      <div class="h5" style="margin-top:16px">改分组</div>
      <div class="chips">${[UNGROUPED,...GROUPS.map(g=>g.name)].map(n=>`<button class="chip ${n===(s.grp||UNGROUPED)?'on':''}" data-setgrp="${esc(n)}">${esc(n)}</button>`).join('')}</div>
      <div class="h5" style="margin-top:16px">状态</div>
      <button class="btn sm" data-act="toggleenabled">${s.enabled?'停用（所有工具读不到）':'启用'}</button>`;
  }else if(state.tab==='files'){
    body=(detail?.files||[]).map(f=>`<div class="frow"><span>${esc(f)}</span></div>`).join('')||'<div class="empty">没有文件</div>';
  }else if(state.tab==='ver'){
    body=`<div class="kv"><span>内容指纹</span><span class="mono" style="word-break:break-all">${esc(detail?.contentHash||'—')}</span></div>
      <div class="kv"><span>文件数</span><span>${(detail?.files||[]).length}</span></div>
      <div class="kv"><span>忽略项</span><span>BUILD_INFO.json · .DS_Store · Thumbs.db · .git</span></div>
      ${s.source==='git'?`<div class="h5" style="margin-top:16px">上游版本</div>
        <div class="kv"><span>来源 commit</span><span class="mono" style="word-break:break-all">${esc((state.upstream||{}).localCommit||'—')}</span></div>
        <div class="kv"><span>状态</span><span>${esc((state.upstream||{}).status||'未检查')}</span></div>
        ${(state.upstream||{}).localModified?'<div class="ti" style="color:var(--warn)">本地内容已改动，与导入时不一致</div>':''}
        <button class="btn sm" style="margin-top:10px" data-act="upstream">检查上游</button>`:''}`;
  }else{
    const warns=detail?.warnings||[];
    const fm=detail?.frontmatter||{}, tree=detail?.frontmatterTree||{};
    const nested=Object.keys(tree).filter(k=>tree[k]&&typeof tree[k]==='object');
    const rest=Object.entries(fm).filter(([k])=>k!=='name'&&k!=='description');
    body=`<div class="kv"><span>SKILL.md</span><span>${s.manifest?'存在':'缺失'}</span></div>
      <div class="kv"><span>frontmatter</span><span>${warns.length?warns.map(w=>esc(w.msg)).join('；'):'合法'}</span></div>
      <div class="kv"><span>name</span><span class="mono">${esc(fm.name||'—')}</span></div>
      <div class="h5" style="margin-top:14px">description</div>
      <div class="ds" style="white-space:pre-wrap;margin-top:4px">${esc(fm.description||'—')}</div>
      ${rest.length?`<div class="h5" style="margin-top:14px">其他字段</div>
        ${rest.map(([k,v])=>`<div class="kv"><span class="mono">${esc(k)}</span><span>${esc(v)}</span></div>`).join('')}`:''}
      ${nested.length?`<div class="h5" style="margin-top:14px">嵌套字段</div>
        <pre class="mono ds" style="white-space:pre-wrap;margin-top:6px;max-height:220px;overflow:auto">${esc(JSON.stringify(Object.fromEntries(nested.map(k=>[k,tree[k]])),null,2))}</pre>`:''}
      <div class="kv" style="margin-top:12px"><span>接入方式</span><span>目录链接（junction）· 零副本</span></div>`;
  }
  return `<div class="dh"><div class="tile" style="background:${tint(s.id).bg};color:${tint(s.id).fg}">${s.id[0].toUpperCase()}</div>
      <div class="dh-main"><b>${esc(s.id)}</b><div class="ti">${esc(s.desc)}</div></div>
      <button class="iconbtn" data-act="closedrawer" title="关闭">×</button></div>
    <div class="dtabs">${tabs.map(([k,l])=>`<button class="${state.tab===k?'on':''}" data-tab="${k}">${l}</button>`).join('')}</div>
    <div class="dbody">${body}</div>`;
}

/* 摊开的分组：把一叠卡片铺成网格。成员卡沿用仓库里那张 card，
   点成员会关掉弹层、直接开右侧抽屉（改分组 / 看文件都在抽屉里）。 */
function viewDeckSheet(){
  const name=state.deck;
  const items=DATA.filter(s=>name===UNGROUPED?!s.grp:s.grp===name)
    .sort((a,b)=>String(b.addedAt).localeCompare(String(a.addedAt)));
  const color=name===UNGROUPED?null:grpColor(name);
  const on=items.filter(s=>s.enabled).length;
  const recent=items.map(s=>String(s.addedAt||'')).sort().pop()||'';
  const dot=color?`background:${color}`:'background:transparent;box-shadow:inset 0 0 0 1.5px var(--line-2)';
  return `<div class="sheet deck-sheet"><div class="sh">
      <b><span class="gdot" style="${dot}"></span>${esc(name)}</b>
      <button data-act="closedeck" title="关闭">×</button></div>
    <div class="sb">
      <div class="dsum"><span class="st">${items.length} 个 skill</span><span class="sep2"></span>
        <span class="st">启用 ${on}</span><span class="sep2"></span><span class="st">停用 ${items.length-on}</span>
        <span class="lbl">${recent?`最近加入 ${esc(fmt(recent))}`:''}</span></div>
      ${items.length?`<div class="dcards nogrp">${items.map((s,i)=>cardHTML(s,{delay:i*20,nodrag:true})).join('')}</div>`
        :`<div class="empty">这个分组还是空的。到「卡片」视图把 skill 拖到左侧分组，或直接拖到这叠上。</div>`}
    </div>
    <div class="sf">
      ${name===UNGROUPED?'':`<button class="btn" style="margin-right:auto" data-act="editdeck">编辑分组</button>`}
      ${items.length?`<button class="btn" data-act="deckonly">只看这组</button>`:''}
      <button class="btn pri" data-act="closedeck">关闭</button></div></div>`;
}
function viewToolModal(m){
  const editing=m.mode==='edit';
  return `<div class="sheet"><div class="sh"><b>${editing?'修正工具':'添加工具'}</b><button data-act="closemodal">×</button></div>
    <div class="sb">
      <div class="ti">填这个工具的 skill 目录即可。常用工具可以直接点下面的名字预填。</div>
      ${(state.catalog||[]).length?`<div class="chips" style="margin-top:10px">${state.catalog.map(c=>`<button class="tag qtag" data-filltool="${esc(c.id)}">${esc(c.name)}</button>`).join('')}</div>`:''}
      <div class="h5" style="margin-top:14px">工具 ID</div>
      <input id="tID" class="ctrl" value="${esc(m.id||'')}" placeholder="cursor（小写英文，作为文件名）" autocomplete="off">
      <div class="h5" style="margin-top:12px">显示名称</div>
      <input id="tName" class="ctrl" value="${esc(m.name||'')}" placeholder="Cursor" autocomplete="off">
      <div class="h5" style="margin-top:12px">Skill 目录（每行一个，按顺序探测）</div>
      <textarea id="tDirs" class="ctrl" placeholder="%USERPROFILE%/.cursor/skills">${esc((m.dirs||[]).join('\n'))}</textarea>
      <div class="h5" style="margin-top:12px">入口文件名</div>
      <input id="tMarker" class="ctrl" value="${esc(m.marker||'SKILL.md')}" placeholder="SKILL.md" autocomplete="off">
      <div class="ti" style="margin-top:10px">接入方式固定为目录链接（junction）：仓库持有唯一副本，工具目录里只放链接。</div>
      ${m.err?`<div class="ti" style="color:var(--danger);margin-top:10px">${esc(m.err)}</div>`:''}
    </div>
    <div class="sf"><button class="btn" data-act="closemodal">取消</button>
      <button class="btn pri" data-act="savetool">保存并检测</button></div></div>`;
}

function viewModal(){
  if(state.discover){
    const d=state.discover,items=d.items||[];
    return `<div class="sheet" style="width:min(640px,calc(100vw - 40px))"><div class="sh"><b>接入工具</b><button data-act="closediscover">×</button></div>
      <div class="sb">
        <div class="ti">${d.loading?'正在扫描本机…':`扫描了 ~、AppData 和各工具自己的配置目录（含目录链接），找到 ${items.length} 个工具。`}</div>
        ${d.loading?`<div class="scanwait"><span class="spin"></span><span>正在检查常见工具与自定义目录…</span></div>`
          :items.length?`<div class="disclist">${items.map(it=>`<div class="disc">
            <div class="disc-main">
              <div class="disc-title"><b>${esc(it.name)}</b>
                <span class="tag">${it.configured?'已接入':(it.known?'已识别':'目录发现')}</span>
                ${it.conflict?`<span class="mini" style="color:var(--warn)">同名工具的另一个目录</span>`:''}
                <span class="mini">${it.skillCount} 个 skill</span></div>
              <div class="mono disc-path">${esc(it.activeDir||'')}</div>
            </div>
            ${it.configured?`<span class="mini">${it.adapterSource==='builtin'?'内置':'自定义'}</span>`
              :`<button class="btn pri sm" data-act="adoptdisc" data-id="${esc(it.id)}">接入</button>`}
          </div>`).join('')}</div>`
          :`<div class="empty">没有发现可接入的工具目录。</div>`}
        ${d.error?`<div class="ti" style="color:var(--danger);margin-top:10px">${esc(d.error)}</div>`:''}
      </div>
      <div class="sf"><button class="btn" data-act="manualtool">手动填写路径</button>
        <button class="btn" data-act="rescan">重新扫描</button>
        <button class="btn pri" data-act="closediscover">完成</button></div></div>`;
  }
  if(state.cp){
    const d=state.cp;
    return `<div class="sheet" style="width:min(720px,calc(100vw - 40px))"><div class="sh"><b>检查点差异 · ${esc(d.summary)}</b><button data-act="closecp">×</button></div>
      <div class="sb">
        <div class="kv2"><span>时间</span><span>${esc(d.at)}</span></div>
        <div class="kv2"><span>账本指纹</span><span class="mono">${d.ledger.match?'一致':'已漂移'}</span></div>
        <div class="h5" style="margin-top:14px">该文件检查点执行了什么</div>
        ${(d.changes||[]).map(c=>`<div class="op"><span class="tag">${esc(c.label)}</span><div>
          <b>${esc(c.op)}</b><div class="mono" style="font-size:10px;word-break:break-all">${esc(c.before||'')} → ${esc(c.after||'')}</div>
          ${c.note?`<div class="ti">${esc(c.note)}</div>`:''}</div></div>`).join('')||'<div class="empty">没有文件系统改动。</div>'}
        ${d.conflicts.length?`<div class="h5" style="margin-top:14px;color:var(--danger)">当前不能恢复</div>
          ${d.conflicts.map(c=>`<div class="ti" style="color:var(--danger)">${esc(c.msg)}${c.hint?' · '+esc(c.hint):''}</div>`).join('')}`
        :`<div class="kv2" style="margin-top:14px"><span>可恢复</span><span style="color:var(--ok)">是 · ${d.restoreOps.length} 步补偿操作</span></div>`}
      </div>
      <div class="sf"><button class="btn" data-act="closecp">关闭</button>
        ${d.restorable?`<button class="btn pri" data-act="restorecp" data-id="${esc(d.id)}">预演恢复</button>`:''}</div></div>`;
  }
  if(state.plan){
    const p=state.plan;
    // 弹层里不再画常驻滚动条，所以「一共几步」必须写在标题行：只看到前 6 步
    // 就点确认，等于漏看后面的写入。
    const ops=(p.result.data&&p.result.data.ops)||[];
    return `<div class="sheet"><div class="sh"><b>预演 · ${esc(p.summary)}</b><button data-act="cancelplan">×</button></div>
      <div class="sb"><div class="ti" style="margin-bottom:10px">以下是 core 将要执行的每一步${ops.length?`，共 ${ops.length} 步`:''}，确认后才写盘。${ops.length>6?'列表可滚动查看全部。':''}</div>
      ${ops.map(o=>`<div class="op"><div>
        <b>${esc(o.op)}</b><div class="mono" style="font-size:10px;word-break:break-all">${esc(o.path||'')}${o.target?` → ${esc(o.target)}`:''}</div>
        ${o.note?`<div class="ti">等价命令：${esc(o.note)}</div>`:''}</div></div>`).join('')||'<div class="empty">这条操作没有文件系统改动。</div>'}
      <div class="kv2" style="margin-top:14px"><span>检查点</span><span>${p.kind==='skill'?(p.argv.includes('--replace')?'替换会生成检查点，旧版留在备份区，可恢复':'不覆盖已有内容，不生成检查点'):'执行后自动生成，可恢复'}</span></div>
      ${state.progress?`<div id="progressBox" class="pgbox"></div>`:''}</div>
      <div class="sf"><button class="btn" data-act="cancelplan">${state.progress?.done?'关闭':'取消'}</button>
        ${state.progress?.done?'':`<button class="btn pri" data-act="confirmplan">确认执行</button>`}</div></div>`;
  }
  // 清单挂在预演之后、抽屉之前：纳入会先生成计划，用户从预演退回来时要看到
  // 刷新后的清单（而不是一份已经过期的「未入库」）。
  if(state.intakeOpen)return viewIntake();
  if(state.deck)return viewDeckSheet();
  const m=state.modal;if(!m)return '';
  if(m.kind==='repo')return `<div class="sheet"><div class="sh"><b>初始化仓库</b><button data-act="closemodal">×</button></div>
    <div class="sb"><div class="ti">仓库是 skill 的唯一副本，工具目录只放链接。已有内容不会被清空。</div>
      <div class="h5" style="margin-top:14px">仓库目录</div>
      <input id="repoPath" class="ctrl" value="${esc(m.path||'D:/skills')}" autocomplete="off">
      ${m.err?`<div class="ti" style="color:var(--danger);margin-top:10px">${esc(m.err)}</div>`:''}</div>
    <div class="sf"><button class="btn" data-act="closemodal">取消</button>
      <button class="btn pri" data-act="doinitrepo">初始化</button></div></div>`;
  if(m.kind==='tool')return viewToolModal(m);
  const del=m.mode==='del',edit=m.mode==='edit';
  return `<div class="sheet"><div class="sh"><b>${del?'删除分组':edit?'编辑分组':'新建分组'}</b><button data-act="closemodal">×</button></div>
    <div class="sb">${del?`<div class="ti">删除后，成员退回「未分组」，skill 本身不会被删除。</div>
      <div class="kv2" style="margin-top:10px"><span>${esc(m.name)}</span><span>${m.count||0} 个成员</span></div>`
      :`<input id="gname" value="${esc(m.draft||'')}" placeholder="例如：文档、技术、客户项目" autocomplete="off">
        <div class="h5" style="margin-top:14px">颜色</div><div class="chips">${PALETTE.map(c=>`<button class="sw ${m.color===c?'on':''}" style="background:${c}" data-swatch="${c}"></button>`).join('')}</div>
        ${m.err?`<div class="ti" style="color:var(--danger);margin-top:10px">${esc(m.err)}</div>`:''}`}</div>
    <div class="sf">${edit?`<button class="btn danger" style="margin-right:auto" data-act="groupdel">删除分组</button>`:''}
      <button class="btn" data-act="closemodal">取消</button>
      <button class="btn ${del?'danger':'pri'}" data-act="${del?'dogroupdelete':'dogroupsave'}">${del?'删除':'保存'}</button></div></div>`;
}

/* 启动/体检自救条：仓库没初始化或有未完成事务时，必须在主界面里给入口，
   否则用户只能看到空白页或一堆 E_RECOVERY_PENDING。 */
function alertBars(){
  let out='';
  if(!state.repo||!state.repo.path){
    out+=`<div class="notice"><svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"><circle cx="8" cy="8" r="6"/><path d="M8 4.8v3.6M8 11h.01"/></svg>
      <span>仓库尚未初始化，skill 列表无法读取。</span><span class="r"><button class="btn sm pri" data-act="initrepo">初始化仓库</button></span></div>`;
  }
  const rec=REPORT.recovery||{};
  const pending=rec.pending||[];
  if(rec.needsRecovery||pending.length){
    const first=pending[0]||{};
    out+=`<div class="notice"><svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"><circle cx="8" cy="8" r="6"/><path d="M8 4.8v3.6M8 11h.01"/></svg>
      <span>有 ${rec.count||pending.length} 个未完成的写事务，写操作已暂停。</span><span class="r">
      ${first.id?`<button class="btn sm" data-act="recoverplan" data-txn="${esc(first.id)}">预演回滚</button>
      <button class="btn sm" data-act="recoverkeep" data-txn="${esc(first.id)}">保留现状</button>`:''}</span></div>`;
  }
  return out;
}

function render(){
  const map={library:viewLibrary,tools:viewTools,import:viewImport,doctor:viewDoctor,history:viewHistory,effective:viewEffective,matrix:viewMatrix};
  renderSide();
  // 没仓库时，库页整页换成引导；其余页（工具/体检）仍能看，保留自救条。
  const body=state.repoMissing&&state.page==='library'
    ? viewOnboarding()
    : alertBars()+(map[state.page]||viewLibrary)();
  $('#main').innerHTML=body;
  syncDrawer();
  $('#modal').innerHTML=renderModalShell();
  const inp=$('#q');if(inp&&document.activeElement!==inp)inp.value=state.q;
}

/* 抽屉开合：以前 state.sel 只改数据，既没给 .drawer 加 .open，也没给 .app 加
   .drawer-open。于是抽屉永远停在屏幕外，主区也不收窄；更要紧的是它停在屏外
   仍会撑大文档宽度 → 整页能横向拖动，露出右侧那片白底（截图里的空白块）。 */
let drawerTimer=null;
function syncDrawer(){
  const dr=$('#drawer'),appEl=$('.app');
  if(!dr||!appEl)return;
  const want=!!(state.sel&&state.page==='library');
  clearTimeout(drawerTimer);
  if(!want){
    dr.classList.remove('open');
    appEl.classList.remove('drawer-open');
    drawerTimer=setTimeout(()=>{if(!state.sel||state.page!=='library')dr.innerHTML='';},320);
    return;
  }
  const id=state.sel;
  viewDrawer().then(h=>{
    if(state.sel!==id||state.page!=='library')return;
    dr.innerHTML=h;
    dr.classList.add('open');
    appEl.classList.add('drawer-open');
  }).catch(()=>{});
}
function renderModalShell(){
  const inner=viewModal();
  return inner?`<div class="mask">${inner}</div>`:'';
}
let toastTimer=null;
function toast(msg,bad=false){
  const el=$('#toast');el.textContent=msg;el.className='on'+(bad?' bad':'');
  clearTimeout(toastTimer);toastTimer=setTimeout(()=>el.className='',2600);
}

/* ---------------- 预演流程 ---------------- */
async function plan(argv,summary,kind){
  try{
    const res=await api(argv);
    state.plan={argv,summary,result:res,planId:res.planId,kind};
    state.cp=null;
    render();
  }catch(e){toast('错误：'+e.message,true);}
}
async function confirmPlan(){
  const p=state.plan;if(!p||state.busy)return;
  const argv=p.kind==='bind'?['bind','apply','--plan',p.planId]
    :p.kind==='unbind'?['unbind','apply','--plan',p.planId]
    :p.kind==='restore'?['checkpoint','apply','--plan',p.planId]
    :p.kind==='recover'?['recover','apply','--plan',p.planId]
    :p.kind==='batch'?['batch','apply','--plan',p.planId]
    :p.kind==='intake'?['intake','apply','--plan',p.planId]
    :['skill','apply','--plan',p.planId];
  state.progress={step:0,total:0,phase:'',op:'',lines:[],done:false};
  render();paintProgress();
  const j=await run(argv,'已执行，回读校验通过');
  if(j){
    // A partially failed batch keeps its plan id: leave the preview open so
    // the user can retry the remaining items.
    if(j.data?.retryable){state.progress.done=true;state.progress.lines.push('部分成功：可再次确认执行剩余项');paintProgress();return;}
    // 收编一动，未入库清单和差异就过期了：重扫一次，别让已经并进去的那行还挂着「未入库」。
    // 停留在清单上的人应该直接看到「已纳管」，而不是一份过期结论。
    if(state.intake&&p.kind!=='bind'&&p.kind!=='unbind'){
      state.intakeSel=new Set();
      await intakeScan(true);
    }
    if(p.kind==='skill'&&j.data?.mode==='move'&&j.data?.skill){
      if(j.data.linked)toast(`已并入 ${j.data.skill}，并在工具目录就地接回`);
      else if(j.data.linkNote)toast(`已并入 ${j.data.skill}；未接回：${j.data.linkNote}`);
    }
    // Close the preview on success. Leaving it open invites a second click on
    // an already-consumed plan (E_PLAN_STALE / exit code 3).
    state.plan=null;state.progress=null;render();return;
  }
  if(state.progress){
    state.progress.done=true;
    state.progress.lines.push('失败：请查看上方错误提示，预演仍保留');
    paintProgress();
  }
}

/* ---------------- 事件 ---------------- */
document.addEventListener('click',async e=>{
  // 点弹层外的暗区关掉摊开的分组（别的弹层是流程性的，不随手关）
  if(e.target.classList.contains('mask')&&state.deck){state.deck=null;render();return;}
  const el=e.target.closest('[data-page],[data-flag],[data-grp],[data-skill],[data-view],[data-act],[data-setgrp],[data-tab],[data-gmenu],[data-swatch],[data-cp],[data-pick],[data-filltool],[data-deck],[data-efftool],[data-efffilter],[data-mxtool]');
  if(!el)return;
  if(el.dataset.deck){state.deck=el.dataset.deck;state.sel=null;render();return;}
  if(el.dataset.pick){
    const id=el.dataset.pick;
    if(state.selected.has(id))state.selected.delete(id);else state.selected.add(id);
    render();return;
  }
  if(el.dataset.swatch){state.modal.color=el.dataset.swatch;render();return;}
  if(el.dataset.filltool){
    const c=(state.catalog||[]).find(x=>x.id===el.dataset.filltool);
    if(!c)return;
    state.modal={kind:'tool',mode:'new',id:c.id,name:c.name,dirs:c.dirs.slice(),marker:'SKILL.md',err:''};
    render();return;
  }
  if(el.dataset.tab){state.tab=el.dataset.tab;render();return;}
  if(el.dataset.efftool){state.effTool=el.dataset.efftool;state.effFilter='all';render();return;}
  // 生效视图的数字片当筛选器用；切到别的工具时筛选要重置，否则会「换了个工具
  // 还是只剩读不到的」，看着像工具坏了。
  if(el.dataset.efffilter){state.effFilter=el.dataset.efffilter;render();return;}
  // 矩阵列头 → 那个工具的生效视图。矩阵回答「谁没亮」，点进去才回答「为什么没亮」。
  if(el.dataset.mxtool){state.effTool=el.dataset.mxtool;state.effFilter='all';state.page='effective';render();return;}
  if(el.dataset.setgrp){
    await run(['skill','set-group',state.sel,el.dataset.setgrp==='未分组'?'null':el.dataset.setgrp],'分组已更新');return;
  }
  if(el.dataset.gmenu){
    const n=el.dataset.gmenu,g=GROUPS.find(x=>x.name===n);
    state.modal={mode:'edit',name:n,color:g?.color||'#007AFF',draft:n,count:DATA.filter(s=>s.grp===n).length,err:''};render();return;
  }
  if(el.dataset.view){state.view=el.dataset.view;render();return;}
  if(el.dataset.flag!==undefined){
    // 仓库视图（全部 / 启用中 / 已停用）与分组筛选是互斥的：从分组里点
    // 「全部 skill」如果只清 flag，列表仍会被 grp 过滤，看起来像点了没反应。
    state.flag=el.dataset.flag||null;
    if(el.dataset.grp===undefined)state.grp=null;
    state.page='library';render();return;
  }
  if(el.dataset.grp){
    // 反向同理：进入某个分组时清掉启用状态筛选，否则会出现「空分组」的假象。
    state.grp=el.dataset.grp;state.flag=null;state.page='library';render();return;
  }
  if(el.dataset.skill&&!el.dataset.act){state.sel=el.dataset.skill;state.tab='over';state.deck=null;render();return;}
  if(el.dataset.page){state.page=el.dataset.page;state.sel=null;state.modal=null;state.deck=null;render();return;}
  if(el.dataset.cp){
    try{state.cp=(await api(['checkpoint','diff',el.dataset.cp])).data;render();}
    catch(e){toast('读取差异失败：'+e.message,true);}return;
  }
  const a=el.dataset.act;if(!a)return;
  switch(a){
    case 'batchtoggle':state.selectMode=!state.selectMode;if(!state.selectMode)state.selected.clear();render();break;
    case 'batchend':state.selectMode=false;state.selected.clear();render();break;
    case 'batchdo':{
      if(!state.selected.size){toast('请先选择 skill',true);return;}
      await plan(['batch','plan','--skills',[...state.selected].join(','),'--tool',primaryTool(),'--op',el.dataset.op],
        `批量 ${el.dataset.op} · ${state.selected.size} 个`,'batch');
      break;
    }
    case 'themetoggle':{
      const next=document.documentElement.dataset.theme==='dark'?'light':'dark';
      document.documentElement.dataset.theme=next;
      localStorage.setItem('skillm-theme',next);
      syncThemeUI();
      render();break;
    }
    case 'refresh':await load();toast('已刷新');break;
    case 'initrepo':
      state.modal={kind:'repo',path:'D:/skills',err:''};render();break;
    case 'doinitrepo':{
      const p=($('#repoPath')?.value||'').trim();
      if(!p){state.modal.err='请填写仓库目录';render();return;}
      const j=await run(['repo','init','--path',p],'仓库已初始化');
      if(j){state.modal=null;render();}
      // 失败时把原因留在弹窗里：错误多半是「这个目录不可写」，用户需要
      // 看着这条消息就地改路径，而不是去回想刚才那条 toast 说了什么。
      else if(state.modal){
        // core 抛的是 OS 原文（"mkdir Z:\...: Access is denied."），去掉尾部的
        // 句号再接中文，否则会出现「denied.。」这种双句号。
        const raw=(lastError||'').replace(/[.。\s]+$/,'');
        state.modal={...state.modal,err:`初始化失败：${raw||'目录不可写或不可达'}。换一个已存在、可写的目录再试。`};
        render();
      }
      break;
    }
    case 'recoverplan':
      await plan(['recover','plan',el.dataset.txn],'回滚未完成事务','recover');break;
    case 'recoverkeep':
      await run(['recover','keep',el.dataset.txn],'已保留当前磁盘状态');break;
    case 'closedrawer':state.sel=null;render();break;
    case 'closedeck':state.deck=null;render();break;
    case 'editdeck':{
      const n=state.deck,g=GROUPS.find(x=>x.name===n);
      if(!g){toast('「未分组」不是自定义分组，不能改名',true);return;}
      state.deck=null;
      state.modal={mode:'edit',name:n,color:g.color||'#007AFF',draft:n,count:DATA.filter(s=>s.grp===n).length,err:''};
      render();break;
    }
    case 'deckonly':
      state.grp=state.deck;state.deck=null;state.flag=null;state.view='group';render();break;
    case 'closemodal':state.modal=null;render();break;
    case 'cancelplan':{
      const id=state.plan?.planId;
      if(id)api(['plan','cancel','--plan',id]).catch(()=>{});
      state.plan=null;state.progress=null;render();break;
    }
    case 'closecp':state.cp=null;render();break;
    case 'restorecp':{
      await plan(['checkpoint','restore',el.dataset.id],'回到检查点','restore');break;
    }
    case 'upstream':{
      try{state.upstream=(await api(['skill','upstream',state.sel])).data;render();toast('已检查上游');}
      catch(e){toast('检查失败：'+e.message,true);}break;
    }
    case 'addgit':{
      const url=($('#gitUrl')?.value||'').trim(),as=($('#gitAs')?.value||'').trim(),ref=($('#gitRef')?.value||'').trim();
      if(!url){toast('请填写 Git 地址',true);return;}
      const argv=['skill','add',url,'--git'];if(as)argv.push('--as',as);if(ref)argv.push('--ref',ref);
      await plan(argv,'从 Git 克隆','skill');break;
    }
    case 'confirmplan':await confirmPlan();break;
    case 'allskills':
      // 侧栏「仓库」= 全部 skill。清掉分组与启用状态筛选，否则列表仍被过滤，
      // 看起来像点了没反应。
      state.page='library';state.grp=null;state.flag=null;state.deck=null;render();break;
    case 'togglegrp':
      state.grpOpen=!state.grpOpen;
      try{localStorage.setItem('skillm-grp-open',state.grpOpen?'1':'0');}catch(e){}
      render();break;
    case 'togglesec':{
      const k=el.dataset.sec==='views'?'viewsOpen':'toolsOpen';
      state[k]=!state[k];
      try{localStorage.setItem('skillm-'+el.dataset.sec+'-open',state[k]?'1':'0');}catch(e){}
      render();break;
    }
    case 'newgroup':state.modal={mode:'new',color:PALETTE[0],draft:'',err:''};render();break;
    case 'dogroupsave':{
      const name=($('#gname')?.value||'').trim();
      if(!name){state.modal.err='名称不能为空';render();return;}
      const m=state.modal;
      const argv=m.mode==='edit'?['group','rename',m.name,name,'--color',m.color]:['group','create',name,'--color',m.color];
      await run(argv,'分组已保存');state.modal=null;render();break;
    }
    case 'groupdel':{
      const m=state.modal;
      if(!m||m.mode!=='edit')return;
      state.modal={mode:'del',name:m.name,count:DATA.filter(s=>s.grp===m.name).length};render();break;
    }
    case 'dogroupdelete':await run(['group','delete',state.modal.name],'分组已删除');state.modal=null;render();break;
    case 'toggleenabled':{
      const s=DATA.find(x=>x.id===state.sel);if(!s)return;
      const turnOn=!s.enabled;
      const j=await run(['skill',turnOn?'enable':'disable',s.id]);
      if(j){
        // Enable now rebuilds the junctions disabled removed; say so instead of
        // letting the user see "启用中" while the tools still cannot read it.
        const n=(j.data?.projections||[]).length,skip=(j.data?.skipped||[]).length;
        if(turnOn)toast(n?`已启用，重建了 ${n} 条投影${skip?`，${skip} 个工具被跳过`:''}`:'已启用（没有需要重建的投影）');
        else toast(n?`已停用，断开了 ${n} 条投影`:'已停用');
      }
      break;
    }
    case 'bind':{
      const id=$('#bindSkill_'+el.dataset.tool)?.value;
      if(!id){toast('请先选一个 skill',true);return;}
      await plan(['bind','plan','--skill',id,'--tool',el.dataset.tool],`接入 ${id} → ${el.dataset.tool}`,'bind');break;
    }
    case 'bindgap':
      await plan(['bind','plan','--skill',el.dataset.skill,'--tool',el.dataset.tool],`接入 ${el.dataset.skill} → ${el.dataset.tool}`,'bind');break;
    case 'bindcell':
      await plan(['bind','plan','--skill',el.dataset.skill,'--tool',el.dataset.tool],`接入 ${el.dataset.skill} → ${el.dataset.tool}`,'bind');break;
    case 'unbind':await plan(['unbind','plan','--skill',el.dataset.skill,'--tool',el.dataset.tool],
      `断开 ${el.dataset.skill} → ${el.dataset.tool}`,'unbind');break;
    case 'newtool':await runDiscover();break;
    case 'rescan':await runDiscover();break;
    case 'closediscover':state.discover=null;render();break;
    case 'manualtool':
      state.discover=null;
      state.modal={kind:'tool',mode:'new',id:'',name:'',dirs:[],marker:'SKILL.md',err:''};
      render();break;
    case 'adoptdisc':{
      const it=(state.discover?.items||[]).find(x=>x.id===el.dataset.id);
      if(!it)return;
      const dirs=(it.dirs&&it.dirs.length?it.dirs:[it.activeDir]).filter(Boolean);
      const payload={id:it.id,name:it.name,version:1,
        detect:{dirs,resolve:'realpath',marker:'SKILL.md'},
        skillsDir:'',
        link:{preferred:'junction',fallback:[],entryKind:'dir',atomic:true},
        skill:{manifest:'SKILL.md',
          frontmatter:{required:['name','description'],optional:['allowed-tools','license','version'],nameMustMatchDir:true},
          ignore:['BUILD_INFO.json','.DS_Store','Thumbs.db']},
        verify:{readBack:true,requireParsableFrontmatter:true},
        disable:{mode:'unlink'}};
      const j=await run(['tool','adapter','save','--b64',b64(JSON.stringify(payload))],'');
      if(!j)return;
      state.discover=null;render();
      toast(j.data.status==='detected'?`已接入 ${it.name}`:`${it.name} 已保存，但目录没通过检测`);
      break;
    }
    case 'edittool':{
      const t=TOOLS.find(x=>x.id===el.dataset.tid);if(!t)return;
      state.modal={kind:'tool',mode:'edit',id:t.id,name:t.name,
        dirs:t.candidates.length?t.candidates.map(c=>c.dir):[],marker:t.marker||'SKILL.md',err:''};
      render();break;
    }
    case 'savetool':{
      const id=($('#tID')?.value||'').trim().toLowerCase();
      const name=($('#tName')?.value||'').trim()||id;
      const dirs=($('#tDirs')?.value||'').split('\n').map(s=>s.trim()).filter(Boolean);
      const marker=($('#tMarker')?.value||'').trim()||'SKILL.md';
      if(!id){state.modal.err='请填写工具 ID';render();return;}
      if(!dirs.length){state.modal.err='至少填一个 Skill 目录';render();return;}
      const payload={id,name,version:1,
        detect:{dirs,resolve:'realpath',marker},
        skillsDir:'',
        link:{preferred:'junction',fallback:[],entryKind:'dir',atomic:true},
        skill:{manifest:marker,
          frontmatter:{required:['name','description'],optional:['allowed-tools','license','version'],nameMustMatchDir:true},
          ignore:['BUILD_INFO.json','.DS_Store','Thumbs.db']},
        verify:{readBack:true,requireParsableFrontmatter:true},
        disable:{mode:'unlink'}};
      const j=await run(['tool','adapter','save','--b64',b64(JSON.stringify(payload))],'');
      if(!j)return;
      state.modal=null;render();
      toast(j.data.status==='detected'?'已保存，并识别到目录':'已保存，但没找到目录 — 检查路径');
      break;
    }
    case 'deltool':{
      const id=el.dataset.tid,t=TOOLS.find(x=>x.id===id)||{},n=t.bindings||0;
      const what=t.editable?`删除自定义工具「${t.name||id}」`:`移除内置工具「${t.name||id}」（可随时恢复）`;
      const extra=n?`\n该工具还有 ${n} 条投影，会一并断开（检查点可恢复），仓库里的 skill 不会被删除。`
        :`\n仓库里的 skill 不会被删除。`;
      if(!confirm(what+'？'+extra))return;
      const j=await run(['tool','adapter','remove',id],'');
      if(!j)return;
      toast(n?`已移除，断开 ${n} 条投影`:'已移除工具');
      break;
    }
    case 'restoretool':
      await run(['tool','adapter','restore',el.dataset.tid],'已恢复工具');break;
    case 'newskill':{
      const name=($('#newName')?.value||'').trim(),desc=($('#newDesc')?.value||'').trim();
      if(!name){toast('请填写名称',true);return;}
      await run(['skill','new',name,'--desc',desc||'Describe when this skill should be used.'],'已新建');break;
    }
    case 'impmode':state.impMode=el.dataset.mode;render();break;
    case 'addfolder':{
      const p=($('#impPath')?.value||'').trim(),as=($('#impAs')?.value||'').trim();
      if(!p){toast('请填写文件夹路径',true);return;}
      const move=state.impMode==='move';
      const argv=['skill','add',p];if(move)argv.push('--move');if(as)argv.push('--as',as);
      await plan(argv,move?'收编（移动）文件夹':'复制文件夹进仓库','skill');break;
    }
    case 'intake':{
      state.intakeOpen=true;
      await intakeScan(!state.intake);
      render();break;
    }
    case 'intakerescan':{
      await intakeScan(false);render();break;
    }
    case 'intakepick':{
      const p=el.dataset.path;
      if(state.intakeSel.has(p))state.intakeSel.delete(p);else state.intakeSel.add(p);
      render();break;
    }
    case 'intakepickall':{
      const rows=(state.intake&&state.intake.rows)||[];
      if(state.intakeSel.size)state.intakeSel=new Set();
      else rows.filter(r=>r.verdict==='new'||r.verdict==='diff'||r.verdict==='same')
        .forEach(r=>state.intakeSel.add(r.path));
      render();break;
    }
    case 'intakeadopt':{
      const rows=((state.intake&&state.intake.rows)||[]).filter(r=>state.intakeSel.has(r.path));
      if(!rows.length){toast('先勾选要纳入的 skill',true);break;}
      const paths=rows.map(r=>r.path);
      const argv=['intake','plan','--paths',paths.join(',')];
      // 同名（不同版或内容相同）必须先让工具目录那份接管：--replace 会把旧版
      // 整份移进备份区，这是「更新进去」唯一的可回退实现。
      if(rows.some(r=>r.verdict!=='new'))argv.push('--replace');
      await plan(argv,`纳入 ${paths.length} 个 skill`,'intake');break;
    }
    case 'intakemgd':{
      state.intakeManaged=!state.intakeManaged;render();break;
    }
    case 'intakeclose':{
      state.intakeOpen=false;render();break;
    }
  }
});
document.addEventListener('input',e=>{if(e.target.id==='q'){state.q=e.target.value;render();}});
document.addEventListener('change',e=>{
  if(e.target.id==='sortSel'){state.sort=e.target.value;render();return;}
  if(e.target.id==='flagSel'){
    let v=e.target.value;
    if(v==='__grp')return;
    // 选回「全部」时值会变成空串；空串仍是合法筛选（全部），不能用 falsy 判断跳过。
    state.flag=v?v:null;state.grp=null;state.page='library';render();
  }
});
document.addEventListener('keydown',e=>{
  if(e.key==='/'&&!['INPUT','TEXTAREA'].includes(document.activeElement.tagName)){
    e.preventDefault();$('#q')?.focus();
  }
  if(e.key==='Escape'){state.modal=null;state.plan=null;state.sel=null;state.discover=null;state.deck=null;state.intakeOpen=false;render();}
});

/* 拖拽归类 */
let dragId=null;
document.addEventListener('dragstart',e=>{const el=e.target.closest('[data-skill]');if(el){dragId=el.dataset.skill;}});
document.addEventListener('dragover',e=>{
  const el=e.target.closest('[data-dropgrp],[data-grp]');if(el){e.preventDefault();$$('.drop').forEach(x=>x.classList.remove('drop'));el.classList.add('drop');}
});
document.addEventListener('dragleave',e=>{const el=e.target.closest('[data-dropgrp],[data-grp]');if(el)el.classList.remove('drop');});
document.addEventListener('drop',async e=>{
  const el=e.target.closest('[data-dropgrp],[data-grp]');
  if(el&&dragId){e.preventDefault();el.classList.remove('drop');
    const g=el.dataset.dropgrp||el.dataset.grp;
    await run(['skill','set-group',dragId,g===UNGROUPED?'null':g],'已归类到 '+g);dragId=null;}
});
document.addEventListener('dragend',()=>{$$('.drop').forEach(x=>x.classList.remove('drop'));dragId=null;});

const _qs=new URLSearchParams(location.search);
if(_qs.get('q'))state.q=_qs.get('q');
if(_qs.get('page'))state.page=_qs.get('page');
if(_qs.get('grp'))state.grp=_qs.get('grp');
if(_qs.get('view'))state.view=_qs.get('view');
if(_qs.get('deck'))state.deck=_qs.get('deck');
// 分组区的展开状态跟主题一样记在本地，重开窗口保持上次的选择
try{if(localStorage.getItem('skillm-grp-open')==='0')state.grpOpen=false;}catch(e){}
try{if(localStorage.getItem('skillm-tools-open')==='0')state.toolsOpen=false;}catch(e){}
try{if(localStorage.getItem('skillm-views-open')==='0')state.viewsOpen=false;}catch(e){}

/* 主题按钮只有一个：图标和 title 跟着当前主题走（浅色显示月亮，深色显示太阳）。 */
function syncThemeUI(){
  const dark=document.documentElement.dataset.theme==='dark';
  document.documentElement.style.colorScheme=dark?'dark':'light';
  const b=$('#themeBtn');
  if(b){const t=dark?'切换到浅色':'切换到深色';b.title=t;b.setAttribute('aria-label',t);}
}

const _tq=new URLSearchParams(location.search).get('theme');
try{document.documentElement.dataset.theme=_tq||localStorage.getItem('skillm-theme')||'light';}catch(e){}
if(_tq)document.documentElement.dataset.theme=_tq;
syncThemeUI();
try{window.runtime?.EventsOn?.('skillm:event',onCoreEvent);}catch(e){}
load().catch(e=>toast('加载失败：'+e.message,true));
