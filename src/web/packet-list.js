import {esc} from './lib.js'

const stages = {
  syn: ['握手 1/3','发起连接','发起方发送 SYN，同步初始序列号。'],
  synack: ['握手 2/3','响应连接','对端用 ACK 确认发起方的 SYN，同时发送自己的 SYN。'],
  connected: ['握手 3/3','连接建立','发起方的序列号与确认号均匹配，已观察到完整三次握手。'],
  connectedFin: ['握手 3/3 · 挥手 1/4','建连后立即关闭','同一个包确认了对端 SYN，并发送 FIN 结束本方向的数据。'],
  orphan: ['握手响应','未见请求','看到了 SYN + ACK，当前缓存未见对应的初始 SYN。'],
  mismatch: ['握手响应','序号不匹配','无法与当前请求的方向、序列号或确认号对应，未计为完整握手。'],
  fin1: ['挥手 1/4','发起关闭','这是当前连接中先看到的 FIN。发送方结束本方向的数据传输，仍可接收对端数据。'],
  fin2: ['挥手 2/4','确认关闭','对端确认了首个 FIN，仍可继续发送数据。'],
  fin3: ['挥手 3/4','对端关闭','对端也发送了 FIN，等待对它的确认。'],
  fin23: ['挥手 2+3/4','合并确认与关闭','对端在确认首个 FIN 的同一个包中发送了自己的 FIN，两个步骤合并。'],
  fin4: ['挥手 4/4','双向关闭','序列号与确认号匹配，双方的 FIN 都已得到确认。'],
  crossFin: ['双向 FIN','未见首个确认','对端也发出了 FIN，可能同时关闭，或采集未覆盖中间的确认。'],
  crossAck: ['关闭确认','确认对端 FIN','观察到两个方向的 FIN 后，当前包确认了反向的 FIN。'],
  finOther: ['关闭请求','另一个 FIN','FIN 序列位置与前一次不一致，未计作同一次挥手。'],
  invalid: ['标志异常','SYN 与 FIN 同时置位','组合不符合常规连接流程。'],
  reset: ['连接复位','强制中断','检测到 RST。请结合发送方向及两端日志判断来源和原因。'],
  refused: ['握手复位','连接被拒绝','RST 的确认号匹配初始 SYN。请核对服务监听及链路上的访问策略。']
}
const handshake=['syn','synack','connected','connectedFin','orphan','mismatch','refused']
const closing=['fin1','fin2','fin3','fin23','fin4','connectedFin','crossAck','crossFin','finOther']
const warning=['reset','refused','invalid','mismatch']
const endpoint=(ip,port)=>!port?ip:(ip.includes(':')?'['+ip+']':ip)+':'+port
const route=p=>endpoint(p.Src,p.SP)+' → '+endpoint(p.Dst,p.DP)
const flags=p=>p.Info.replaceAll(', ',' + ')
const stamp=p=>new Date(p.Time).toTimeString().slice(0,8)+'.'+String(p.Time%1000).padStart(3,'0')
const hasAck=p=>p.Info.includes('ACK')
const eventTone=p=>warning.includes(p.Stage)?'danger':closing.includes(p.Stage)?'end':'start'
const dnsErrors=['无错误','格式错误','服务器故障','域名不存在','未实现','拒绝查询']

function describe(p) {
  if(p.Proto==='UDP')return 'UDP 数据报 · 载荷 '+p.DataLen+' B'
  if(p.Proto==='DNS'){
    const code=p.Info.match(/RCODE (\d+)/)?.[1]
    return [p.Info,dnsErrors[code],p.Extra,`载荷 ${p.DataLen} B`].filter(Boolean).join(' · ')
  }
  if(p.Proto==='ARP')return p.Info==='请求'?'请求解析目标 MAC 地址':p.Info==='应答'?'应答目标 MAC 地址':'地址解析'
  if(p.Proto!=='TCP')return [p.Extra,p.Info].filter(Boolean).join(' · ')||'未解析上层协议'
  const title=stages[p.Stage]?.[1]||(p.DataLen?'传输数据':hasAck(p)?'确认收到':'控制段')
  const sequence=!p.Stage && p.DataLen?'Seq '+p.Seq:!p.Stage && hasAck(p)?'Ack '+p.Ack:''
  return [flags(p),title,sequence,p.DataLen?`载荷 ${p.DataLen} B`:''].filter(Boolean).join(' · ')
}

function summary(p){
  const stage=stages[p.Stage]
  const items=[]
  if(stage)items.push(`<b class="dg-tag ${eventTone(p)}">${stage[0]}</b>`)
  if(p.Repeat)items.push(`<b class="dg-tag danger">疑似重传 #${p.Repeat}</b>`)
  if(p.Zero)items.push('<b class="dg-tag danger">零窗口</b>')
  items.push(esc(describe(p)))
  return items.join(' ')
}

function matches(p,filter){
  switch(filter){
    case 'open':return handshake.includes(p.Stage)
    case 'close':return closing.includes(p.Stage)
    case 'rst':return p.Stage==='reset'||p.Stage==='refused'
    case 'retry':return !!p.Repeat
    case 'zero':return !!p.Zero
    default:return true
  }
}

function timeline(p,rows){
  if(!p.Flow)return ''
  const steps=rows.filter(q=>q.Flow===p.Flow && q.Stage && !q.Repeat)
  if(!steps.length)return '<div class="dg-context">当前缓存未见此连接的握手或关闭过程。</div>'
  const lines=[]
  for(const [label,types,end] of [['三次握手',handshake,['connected','connectedFin']],['四次挥手',closing,['fin4']]]){
    const events=steps.filter(q=>types.includes(q.Stage))
    if(!events.length)continue
    const finish=events.find(q=>end.includes(q.Stage))
    const ms=finish?(finish.Micros-events[0].Micros)/1000:-1
    const duration=ms>=0?ms.toFixed(3)+' ms':finish?'已完成':events.some(q=>q.Stage==='refused')?'已复位':events.filter(q=>q.Stage==='crossAck').length===2?'双向确认':'仅见部分步骤'
    const links=events.slice(0,8).map(q=>{
      const tag=stages[q.Stage]
      return `<button data-step="${q.ID}" aria-pressed="${q.ID===p.ID}" title="${esc(stamp(q)+' · '+route(q)+' · '+tag[2])}">#${q.ID} ${tag[1]}</button>`
    })
    lines.push(`<div class="dg-path"><strong>${label}</strong>${links.join('<span>→</span>')}<small>${duration}</small></div>`)
  }
  return lines.join('')
}

function detail(p,rows){
  if(!p)return '选择数据包查看包头与连接过程。列表按新到旧排列，握手和挥手按发生顺序显示。'
  const tcp=p.Proto==='TCP'
  const fields=[
    '已保存 '+p.Saved+' / '+p.Length+' B'+(p.Saved<p.Length?'（截断）':''),
    p.Src&&p.Proto!=='ARP'?(p.Src.includes(':')?'跳数限制 ':'TTL ')+p.TTL:'',
    tcp?'Seq '+p.Seq:'',tcp&&hasAck(p)?'Ack '+p.Ack:'',
    tcp?'窗口原值 '+p.Window:'',tcp?'载荷 '+p.DataLen+' B':''
  ].filter(Boolean)
  const info=[stages[p.Stage]?.[2],p.Repeat?'与 #'+p.Repeat+' 的序列位置重复，可能是重传或重复采集。':'',p.Zero?'发送方通告接收窗口为零。':''].filter(Boolean)
  return `<div class="dg-head"><strong>#${p.ID}　${esc(p.Proto)}</strong><span>${esc(new Date(p.Time).toLocaleDateString()+' '+stamp(p))}</span><b>${esc(route(p))}</b></div>
    <div class="dg-head">${summary(p)}</div>
    <div class="dg-fields">${fields.map(f=>`<span>${esc(f)}</span>`).join('')}</div>
    ${info.length?'<div class="dg-context">'+esc(info.join(' '))+'</div>':''}${timeline(p,rows)}`
}

export function packetList(root){
  const $=s=>root.querySelector(s)
  const list=$('.dg-list'),follow=$('.dg-follow'),panel=$('.dg-detail')
  const controls=['.dg-ip','.dg-port','.dg-proto','.dg-event']
  let latest={rows:[],total:0},snapshot=latest,auto=true,page=0,selected=null
  const resetFilters=()=>controls.forEach(s=>$(s).value='')
  function status(){
    follow.setAttribute('aria-pressed',String(auto))
    follow.textContent='自动滚动 · '+(auto?'开':'关')
    const diff=latest.total-snapshot.total
    $('.dg-pending').textContent=auto?'':diff>0?`列表已固定 · 新增 ${diff.toLocaleString()} 包`:'列表已固定'
    $('.dg-latest').hidden=auto||diff<=0
  }
  function filtered(){
    const ip=$('.dg-ip').value.trim().toLowerCase(),proto=$('.dg-proto').value,event=$('.dg-event').value
    const ports=$('.dg-port').value.trim().split(/[,，\s]+/).filter(Boolean).map(Number)
    return snapshot.rows.filter(p=>
      (!ip||[p.Src,p.Dst].includes(ip)) &&
      (!ports.length||(['TCP','UDP','DNS'].includes(p.Proto)&&(ports.includes(p.SP)||ports.includes(p.DP)))) &&
      (!proto||p.Proto===proto||(proto==='UDP'&&p.Proto==='DNS')) && matches(p,event)
    ).reverse()
  }
  function render(top=true){
    const rows=filtered()
    const last=Math.max(0,Math.ceil(rows.length/100)-1)
    page=Math.min(Math.max(page,0),last)
    $('.dg-count').textContent=`匹配 ${rows.length} 包 · ${page+1}/${last+1} 页`
    $('.dg-prev').disabled=!page
    $('.dg-next').disabled=page===last
    const html=rows.slice(page*100,page*100+100).map(p=>`<tr data-packet="${p.ID}" class="${p.ID===selected?.ID?'dg-selected':''}">
      <td><button>${p.ID}</button></td><td>${stamp(p)}</td><td>${esc(endpoint(p.Src,p.SP))}</td><td>${esc(endpoint(p.Dst,p.DP))}</td>
      <td>${esc(p.Proto)}</td><td>${p.Length}</td><td>${summary(p)}</td></tr>`)
    list.innerHTML=`<table><thead><tr>${['序号','时间','源地址','目的地址','协议','字节','摘要'].map(x=>'<th>'+x+'</th>').join('')}</tr></thead>
      <tbody>${html.join('')||'<tr><td class="dg-empty" colspan="7">暂无匹配记录</td></tr>'}</tbody></table>`
    panel.innerHTML=detail(selected,snapshot.rows)
    if(top)list.scrollTop=0
    status()
  }
  function freeze(){
    if(latest.running){auto=false;status()}
  }
  function locate(id,fromQA=false){
    if(fromQA){snapshot=latest;resetFilters()}
    selected=snapshot.rows.find(p=>p.ID===id)
    if(!selected)return
    freeze()
    let index=filtered().findIndex(p=>p.ID===id)
    if(index<0){$('.dg-event').value='';index=filtered().findIndex(p=>p.ID===id)}
    page=Math.floor(index/100)
    render(false)
    const row=$('.dg-selected')
    if(row)list.scrollTop+=row.getBoundingClientRect().top-list.getBoundingClientRect().top-list.clientHeight/2+row.offsetHeight/2
    if(fromQA)panel.scrollIntoView({block:'center'})
  }
  function refresh(){
    snapshot=latest
    page=0
    selected=null
    render()
  }
  follow.onclick=()=>{
    auto=!auto
    if(auto && (latest.running || snapshot.total!==latest.total))refresh()
    else status()
  }
  $('.dg-latest').onclick=refresh
  $('.dg-filters').oninput=()=>{page=0;selected=null;render()}
  $('.dg-prev').onclick=()=>{freeze();page--;selected=null;render()}
  $('.dg-next').onclick=()=>{freeze();page++;selected=null;render()}
  list.onclick=e=>{
    const row=e.target.closest('[data-packet]')
    if(!row)return
    freeze()
    selected=snapshot.rows.find(p=>p.ID===Number(row.dataset.packet))
    $('.dg-selected')?.classList.remove('dg-selected')
    row.classList.add('dg-selected')
    panel.innerHTML=detail(selected,snapshot.rows)
  }
  panel.onclick=e=>{
    const button=e.target.closest('[data-step]')
    if(button)locate(Number(button.dataset.step))
  }
  refresh()
  return {
    locate:id=>locate(id,true),
    sync(state){
      const changed=state.revision!==latest.revision
      latest=state
      if(changed){resetFilters();refresh();return}
      if((!snapshot.rows.length && state.rows.length) || (auto && state.total!==snapshot.total))refresh()
      else status()
    }
  }
}
