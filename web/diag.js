import {consult} from './consult.js'
import {api,post,esc,toast,save,xlsx} from './lib.js'

const units=['B','KiB','MiB','GiB','TiB','PiB']
function bytes(n) {
  const i=Math.min(units.length-1,Math.floor(Math.log(Math.max(1,n))/Math.log(1024)))
  return (n/1024**i).toFixed(i ? 1 : 0)+' '+units[i]
}
function chart(canvas,series) {
  const w=Math.max(canvas.clientWidth,240),h=canvas.clientHeight,dpr=window.devicePixelRatio||1
  canvas.width=w*dpr
  canvas.height=h*dpr
  const g=canvas.getContext('2d')
  g.scale(dpr,dpr)
  const peak=Math.max(1,...series.flat())
  for(let i=0;i<4;i++){
    g.fillStyle='#e6edf2'
    g.fillRect(0,5+(h-12)*i/3,w,1)
  }
  series.forEach((values,i)=>{
    g.beginPath()
    values.forEach((v,j)=>g.lineTo(w*j/(values.length-1),h-7-v/peak*(h-13)))
    g.lineJoin='round'
    g.lineWidth=2.4
    g.strokeStyle=i?'#4d78d8':'#088578'
    g.stroke()
    g.lineTo(w,h)
    g.lineTo(0,h)
    g.fillStyle=i?'#4d78d812':'#08857813'
    g.fill()
  })
}
const option=(id,title)=>`<option value="${esc(id)}">${esc(title)}</option>`
const table=(titles,rows)=>`<table><thead><tr>${titles.map(x=>`<th>${x}</th>`).join('')}</tr></thead><tbody>${rows.join('')||`<tr><td class="dg-empty" colspan="${titles.length}">暂无匹配记录</td></tr>`}</tbody></table>`
const cells=values=>values.map(x=>`<td>${esc(String(x??''))||'—'}</td>`).join('')
const call=(path,data)=>api('/diag/'+path,data||{})
const filename='NetDesk'
const fail=e=>toast(e.message||String(e))

export function mount(id,el) {
  const root=document.createElement('section')
  root.className='dg-root stack'
  el.append(root)
  const $=s=>root.querySelector(s)
  let closed=false,timer,qa
  function repeat(fn,delay=1000){
    clearTimeout(timer)
    if(!closed) timer=setTimeout(()=>fn().catch(fail),delay)
  }

  function capture(){
    root.innerHTML=`
      <div class="card stack">
        <div class="row">
          <select aria-label="抓包网卡" class="dg-device"><option>正在读取网卡…</option></select>
          <button class="primary dg-start" disabled>开始抓包</button>
          <button class="dg-stop" disabled>停止</button>
          <input class="dg-file" type="file" accept=".pcap,.cap" hidden>
          <button class="dg-open">导入 PCAP</button>
          <button class="dg-save" disabled>导出 PCAP</button>
          <button class="dg-clear" disabled>清空</button>
        </div>
        <div class="dg-help">仅用于已授权的本机网卡。非混杂模式，每包最多 2,048 字节。返回工作台可继续抓包，打开其他功能会请求停止抓包，满 5 分钟自动停止。关闭窗口只会隐藏到系统托盘或 macOS 菜单栏，关闭或刷新前请先单击「停止」。开始或导入会替换缓存。<br>
          问诊保留最近 50 万个包头。表格及 PCAP 导出仅保留最近 2,048 包或 8 MiB，导出文件可能含敏感数据。
          <details><summary>抓包权限与离线文件</summary>Windows 需要安装官方 Npcap，若驱动限管理员使用，请联系管理员。macOS 需要 BPF 读取权限，可请管理员安装 Wireshark 的 ChmodBPF。离线导入无须驱动，支持经典 PCAP 2.4，最大 64 MiB 或 50 万包。</details>
          <div class="dg-error"></div>
        </div>
      </div>
      <section class="card qa"></section>
      <div class="dg-grid">
        <div class="card">
          <div class="dg-state"></div>
          <canvas class="dg-chart" aria-label="每秒抓取字节数"></canvas>
          <div class="muted dg-foot"></div>
        </div>
        <div class="card">
          <h3>原始包缓存概览</h3>
          <div class="dg-notes"></div>
          <div class="muted">仅统计原始包缓存。上方问诊使用保留的全部包头。</div>
        </div>
      </div>
      <div class="card stack">
        <div class="row dg-filters">
          <input class="dg-ip" aria-label="源或目的 IP" placeholder="源或目的 IP">
          <input class="dg-port" aria-label="源或目的端口" placeholder="端口，如 80,443" inputmode="numeric">
          <select aria-label="协议" class="dg-proto">${option('','全部协议')+['TCP','UDP','DNS','ARP','ICMP','ICMPv6','IPv4','IPv6','其他'].map(x=>option(x,x)).join('')}</select>
          <span class="dg-count muted"></span>
          <button class="dg-prev">上页</button><button class="dg-next">下页</button>
        </div>
        <div class="dg-detail"></div>
        <div class="tablewrap dg-list"></div>
      </div>`
    const device=$('.dg-device'),file=$('.dg-file')
    let available=false,busy=false,epoch=0,page=0,state={rows:[],running:false},selected=null
    qa=consult($('.qa'),id=>{
      const index=state.rows.findIndex(p=>p.ID===id)
      if(index<0)return
      for(const c of ['.dg-ip','.dg-port','.dg-proto'])$(c).value=''
      page=Math.floor((state.rows.length-1-index)/100)
      detail(state.rows[index]);renderRows()
      $('.dg-detail').scrollIntoView({block:'center'})
      $('.dg-list tr.dg-selected')?.scrollIntoView({block:'nearest'})
    })
    el.activity=()=>state.running?{target:state.source||device.selectedOptions[0]?.textContent,detail:"已抓取 "+state.total+" 包"}:null
    function controls(){
      qa.sync(state,busy)
      const running=state.running,empty=!state.rows.length
      $('.dg-start').disabled=running||busy||!available
      device.disabled=running||busy||!available
      $('.dg-stop').disabled=!running||busy
      $('.dg-save').disabled=empty||busy
      $('.dg-clear').disabled=empty||running||busy
      $('.dg-open').disabled=running||busy
    }
    function renderRows(){
      const ip=$('.dg-ip').value.trim().toLowerCase(),proto=$('.dg-proto').value
      const ports=$('.dg-port').value.trim().split(/[,，\s]+/).filter(Boolean).map(Number)
      const rows=state.rows.filter(p=>
        (!ip||[p.Src,p.Dst].includes(ip)) &&
        (!ports.length||(['TCP','UDP','DNS'].includes(p.Proto)&&(ports.includes(p.SP)||ports.includes(p.DP)))) &&
        (!proto||p.Proto===proto||(proto==='UDP'&&p.Proto==='DNS'))
      ).reverse()
      const last=Math.max(0,Math.ceil(rows.length/100)-1)
      page=Math.min(Math.max(page,0),last)
      $('.dg-count').textContent=`匹配 ${rows.length} 包 · ${page+1}/${last+1} 页`
      $('.dg-prev').disabled=!page
      $('.dg-next').disabled=page===last
      $('.dg-list').innerHTML=table(['序号','时间','源地址','目的地址','协议','字节','摘要'],rows.slice(page*100,page*100+100).map(p=>{
        const time=new Date(p.Time)
        return `<tr data-packet="${p.ID}" class="${p.ID===selected?.ID?'dg-selected':''}"><td><button>${p.ID}</button></td>${cells([
          time.toTimeString().slice(0,8)+'.'+String(time.getMilliseconds()).padStart(3,'0'),endpoint(p.Src,p.SP),endpoint(p.Dst,p.DP),p.Proto,p.Length,p.Info
        ])}</tr>`
      }))
    }
    function endpoint(ip,port){return !port?ip:(ip.includes(':')?'['+ip+']':ip)+':'+port}
    function detail(p){
      selected=p
      const pieces=p?[`#${p.ID}  ·  ${new Date(p.Time).toLocaleString()}`,p.Proto+' '+p.Info,endpoint(p.Src,p.SP)+' → '+endpoint(p.Dst,p.DP),
        `已保存 ${p.Saved} / ${p.Length} B`,p.Saved<p.Length?'已截断':'',p.Src&&p.Proto!=='ARP'?'TTL / 跳数限制 '+p.TTL:'',
        p.Proto==='TCP'?`SEQ ${p.Seq}  ·  ACK ${p.Ack}  ·  数据 ${p.DataLen} B`:'']:[]
      $('.dg-detail').textContent=pieces.filter(Boolean).join('    |    ')||'选择表格中的数据包，查看协议头详情。'
    }
    function render(){
      controls()
      const {rows,total,running,note,advice,source}=state
      $('.dg-state').textContent=(running?'● 抓包中':total?'已读取':'待抓包')+'  '+(source||'')+'  ·  共 '+total+' 包'
      const bins=Array(60).fill(0)
      const now=Math.floor((running?Date.now():rows.at(-1)?.Time||Date.now())/1000)
      for(const p of rows){
        const t=now-Math.floor(p.Time/1000)
        if(t>=0&&t<60)bins[59-t]+=p.Length
      }
      chart($('.dg-chart'),[bins])
      $('.dg-foot').textContent=`缓存中最近 60 秒 · 峰值 ${bytes(Math.max(...bins))}/s · 保留 ${rows.length} 包 · 截断 ${rows.filter(p=>p.Saved<p.Length).length} 包 ${note}`
      $('.dg-notes').textContent=(advice||[]).join('\n')||'开始抓包或导入 PCAP，查看 TCP 握手、疑似重传和 DNS 错误。'
      renderRows()
    }
    async function update(){
      const key=++epoch
      try{
        const data=await call('state')
        if(closed||key!==epoch)return
        state=data
        render()
      } finally {
        if(key===epoch&&state.running)repeat(update)
      }
    }
    async function act(fn,reset=false){
      if(busy||closed)return
      busy=true
      epoch++
      clearTimeout(timer)
      controls()
      try{
        await fn()
        if(reset){page=0;detail(null);state.rows=[];state.total=0;state.revision=undefined;controls();for(const c of ['.dg-ip','.dg-port','.dg-proto'])$(c).value=''}
      }catch(e){fail(e)}
      finally{
        if(!closed)await update().catch(fail)
        busy=false
        controls()
      }
    }
    $('.dg-start').onclick=()=>act(async()=>{
      await call('start',{id:device.value})
      state.running=true
      if(closed)await call('stop')
    },true)
    $('.dg-stop').onclick=()=>act(()=>call('stop'))
    $('.dg-clear').onclick=()=>act(()=>call('clear'),true)
    $('.dg-open').onclick=()=>file.click()
    file.onchange=()=>{
      const f=file.files[0]
      file.value=''
      if(!f)return
      if(f.size>64*1024*1024)return toast('文件超过 64 MiB，请先分割')
      act(()=>post('/diag/import',f),true)
    }
    $('.dg-save').onclick=()=>act(async()=>save(await (await post('/diag/export')).blob(),filename+'.pcap'))
    $('.dg-filters').oninput=()=>{page=0;detail(null);renderRows()}
    $('.dg-prev').onclick=()=>{page--;renderRows()}
    $('.dg-next').onclick=()=>{page++;renderRows()}
    $('.dg-list').onclick=e=>{
      const row=e.target.closest('[data-packet]')
      if(!row)return
      detail(state.rows.find(p=>p.ID===Number(row.dataset.packet)))
      renderRows()
    }
    detail(null)
    call('devices').then(({items})=>{
      device.innerHTML=items.map(d=>option(d.Name,d.Label)).join('')
      available=true
    }).catch(e=>{
      device.innerHTML=option('','实时抓包不可用')
      $('.dg-error').textContent=e.message+'。仍可导入 PCAP。'
    }).finally(controls)
    update().catch(fail)
  }
  function traffic(){
    root.innerHTML=`<div class="card stack">
      <div class="row"><select class="dg-adapter" aria-label="网卡"></select>
        <span class="muted">每秒采样 · 最近 60 次</span><button class="dg-pause">暂停</button><button class="dg-unit">切换 Mbps</button><button class="dg-export">导出采样</button>
      </div>
      <div class="dg-grid dg-rates"></div>
      <canvas class="dg-chart dg-tall" aria-label="接收和发送速率"></canvas>
      <div class="dg-info muted"></div>
    </div>
    <div class="card stack"><h3>全部网卡</h3><div class="tablewrap"></div></div>`
    let previous=null,points=new Map(),paused=false,active='',mbps=false
    const rate=v=>mbps?(8*v/1e6).toFixed(3)+' Mbps':bytes(v)+'/s'
    $('.dg-unit').onclick=e=>{
      mbps=!mbps
      e.currentTarget.textContent=mbps?'切换字节/秒':'切换 Mbps'
      draw()
    }
    $('.dg-export').onclick=()=>{
      const rows=[['网卡','时间','接收 B/s','发送 B/s','接收 Mbps','发送 Mbps']]
      for(const [name,p] of points){
        p.times.forEach((t,i)=>{
          const j=60-p.times.length+i,a=p[0][j],b=p[1][j]
          rows.push([name,new Date(t).toLocaleString(),a.toFixed(1),b.toFixed(1),(a*8/1e6).toFixed(4),(b*8/1e6).toFixed(4)])
        })
      }
      if(rows.length===1)return toast('请等待至少一次完整采样')
      xlsx(rows,'网卡流量')
    }
    const selector=$('.dg-adapter')
    el.activity=()=>({target:selector.value||'网卡采样',detail:$('.dg-rates strong')?.textContent||'等待采样',paused})
    function draw(){
      const state=points.get(selector.value)
      if(!state){
        $('.dg-info').textContent='没有可读取计数器的网卡。请检查系统权限或重新启用网卡。'
        $('.dg-rates').textContent=''
        chart($('.dg-chart'),[Array(60).fill(0)])
        return
      }
      $('.dg-rates').innerHTML=['接收','发送'].map((label,i)=>`<div class="dg-rate"><span>${label}</span><strong>${rate(state[i][59])}</strong><span>峰值 ${rate(Math.max(...state[i]))}</span></div>`).join('')
      chart($('.dg-chart'),state)
      $('.dg-info').textContent='曲线根据系统累计字节差值计算。网卡重置或切换后可能需要一次采样。'
    }
    selector.onchange=()=>{active=selector.value;draw()}
    $('.dg-pause').onclick=e=>{
      paused=!paused
      e.currentTarget.textContent=paused?'继续':'暂停'
      if(!paused){previous=null;points.clear();update().catch(fail)}
    }
    let reading=false
    async function update(){
      if(closed||paused||reading)return
      reading=true
      try{
        const data=await call('nic')
        if(closed||paused)return
        const rows=data.rows.filter(x=>x.Available)
        const html=rows.map(n=>option(n.Name,n.Name+(n.Up?'':' · 已停用'))).join('')
        if(selector.dataset.options!==html){
          selector.innerHTML=html
          selector.dataset.options=html
          selector.value=rows.find(n=>n.Name===active)?.Name||rows.find(n=>n.Up&&!n.Loopback&&n.Addresses?.length)?.Name||rows[0]?.Name||''
          active=selector.value
        }
        const next=new Map()
        const view=data.rows.map(n=>{
          const old=previous?.rows.find(x=>x.Name===n.Name&&x.Index===n.Index&&x.Available)
          const dt=old?(data.time-previous.time)/1000:0
          const pair=points.get(n.Name)||[Array(60).fill(0),Array(60).fill(0)]
          if(!pair.times)pair.times=[]
          if(dt>0){pair.times.push(data.time);if(pair.times.length>60)pair.times.shift()}
          const values=['In','Out'].map((key,i)=>{
            const v=dt>0&&n[key]>=old[key]?(n[key]-old[key])/dt:0
            pair[i].shift()
            pair[i].push(v)
            return n.Available&&dt>0?rate(v):'—'
          })
          if(n.Available)next.set(n.Name,pair)
          return '<tr>'+cells([n.Name,n.Up?'已启用':'已停用',...values,n.Available?bytes(n.In):'',n.Available?bytes(n.Out):''])+'</tr>'
        })
        points=next
        previous=data
        $('.tablewrap').innerHTML=table(['网卡','状态','接收速率','发送速率','累计接收','累计发送'],view)
        draw()
      }finally{
        reading=false
        if(!paused)repeat(update)
      }
    }
    update().catch(fail)
  }

  async function local(){
    const isNIC=id==='nic',isConn=id==='connections',isCommands=id==='commands'
    root.innerHTML=`<div class="card stack">
      <div class="row">
        ${isCommands?'<select aria-label="系统命令" class="dg-action"></select>':''}
        ${isConn?'<select aria-label="连接协议" class="dg-type"><option value="">所有协议</option><option>TCP</option><option>UDP</option></select>':''}
        ${!isCommands?'<input class="dg-search" placeholder="'+(isConn?'筛选地址、进程、端口或 PID':isNIC?'筛选网卡、IP 或 MAC':'筛选 IP 或 MAC')+'">':''}
        <button class="primary dg-read">${isCommands?'执行':'刷新'}</button>
        <span class="muted dg-status">读取中…</span>
      </div>
      <div class="tablewrap dg-output"></div>
      <div class="muted">${isNIC?'查看地址、前缀长度与网卡参数。网关和 DNS 可在「网络配置」中查看。':isConn?'仅列出当前用户可读取的连接，进程退出后名称可能不可用。':isCommands?'仅执行列表内的只读命令，输出可能包含内部网络信息。':'仅查询本机已有的 ARP 缓存，不发送网络请求。'}</div>
    </div>`
    const status=$('.dg-status'),output=$('.dg-output'),button=$('.dg-read')
    let data,stamp=''
    function display(){
      if(!data)return
      const q=$('.dg-search')?.value.trim().toLowerCase()||''
      if(isNIC||isConn){
        const proto=$('.dg-type')?.value
        const rows=data.rows.filter(n=>(!proto||proto===n.Proto)&&Object.values(n).join(' ').toLowerCase().includes(q))
        status.textContent=`${rows.length} 条 · ${stamp}${data.truncated?' · 输出已截断':''}`
        if(isNIC){
          output.innerHTML=table(['网卡','状态','IP 地址 / 前缀','MAC 地址','MTU','标志'],rows.map(n=>
            '<tr>'+cells([n.Name,n.Up?'已启用':'已停用'])+'<td>'+(n.Addresses||[]).map(x=>esc(x)).join('<br>')+'</td>'+cells([n.MAC,n.MTU,n.Flags])+'</tr>'))
        }else{
          output.innerHTML=table(['协议','本地地址','远端地址','状态','进程','PID'],rows.map(n=>
            '<tr>'+cells([n.Proto,n.Local,n.Peer,n.State,n.Process,n.PID])+'</tr>'))
        }
      }else{
        status.textContent='更新于 '+stamp
        output.innerHTML='<pre class="dg-terminal"></pre>'
        $('.dg-terminal').textContent=data.text.split('\n').filter(x=>x.toLowerCase().includes(q)).join('\n')||'暂无匹配的记录'
      }
    }
    async function refresh(){
      button.disabled=true
      if(isCommands) $('.dg-action').disabled=true
      status.textContent='读取中…'
      try{
        data=await (isNIC||isConn?call(id):call('run',{id:isCommands?$('.dg-action').value:'arp'}))
        stamp=new Date().toLocaleTimeString()
        display()
      }catch(e){
        status.textContent='读取失败'
        output.textContent=e.message
        data=null
      }finally{button.disabled=false; if(isCommands) $('.dg-action').disabled=false}
    }
    if(isCommands){
      button.disabled=true
      const {items}=await call('commands')
      $('.dg-action').innerHTML=items.map(x=>option(x.ID,x.Title+'  ·  '+x.Line)).join('')
      $('.dg-action').onchange=()=>{output.textContent='';status.textContent='单击执行，读取本机信息'}
      button.disabled=false
      status.textContent='请选择只读命令'
    }else{
      $('.dg-search').oninput=display
      if(isConn)$('.dg-type').onchange=display
      await refresh()
    }
    button.onclick=refresh
  }

  if(id==='capture')capture()
  else if(id==='traffic')traffic()
  else local().catch(fail)
  return ()=>{
    closed=true
    qa?.close()
    clearTimeout(timer)
    if(id==='capture')call('stop').catch(fail)
    root.remove()
  }
}
