(() => {
  'use strict';
  const external = typeof tsExternal !== 'undefined' ? tsExternal : null;
  if (external && location.origin !== external.origin) return;
  if (window.__tsNavigationLoaded) return;
  window.__tsNavigationLoaded = true;
  const base = external ? external.base : '/_tokenshop-navigation/';
  const writePath = external ? base+'save' : '/api/user/auth/tokenshop-navigation';
  const settingsPath = '/system-settings/site/header-navigation';
  const standardPaths = new Set(['/', '/dashboard', '/dashboard/overview', '/pricing', '/rankings', '/about']);
  let config = null, scheduled = false, panel = null, panelDirty = false;
  const element = (tag, text, cls) => {const e=document.createElement(tag);if(text)e.textContent=text;if(cls)e.className=cls;return e;};
  const isNative = a => {try {const u=new URL(a.href,location.href);return u.origin===location.origin&&standardPaths.has(u.pathname);}catch{return false;}};
  const directLinks = e => Array.from(e.children).filter(x=>x.tagName==='A' && !x.closest('[data-ts-nav]'));
  const visibleItems = () => (config?.Enabled ? config.Items : []).filter(v=>v.Enabled&&(!v.LoginOnly||document.cookie.split('; ').includes('new_api_has_session=1')));
  function link(item, mobile=false) {
    const a=element('a',item.Title,mobile?'ts-nav-link ts-nav-mobile-link':'ts-nav-link');
    a.href=item.URL;a.title=item.Title;a.referrerPolicy="no-referrer";if(item.NewTab){a.target='_blank';a.rel='noopener noreferrer';}return a;
  }
  function place(target, key, items, mobile=false, compact=false, before=null) {
    const old=Array.from(target.children).find(e=>e.dataset.tsNav===key);
    const signature=JSON.stringify(items);
    if(!items.length){old?.remove();return;}
    if(old?.dataset.tsSignature===signature)return;
    old?.remove();const wrap=element(compact?'details':'div','',compact?'ts-nav-compact':'ts-nav-items');wrap.dataset.tsNav=key;wrap.dataset.tsSignature=signature;
    if(compact){const summary=element('summary',items.length===1?items[0].Title:'更多服务','ts-nav-summary');wrap.append(summary);const list=element('div','','ts-nav-popover');items.forEach(v=>list.append(link(v,true)));wrap.append(list);}
    else{if(mobile)wrap.classList.add('ts-nav-mobile');items.forEach(v=>wrap.append(link(v,mobile)));}
    if(before&&before.parentElement===target)target.insertBefore(wrap,before);else target.append(wrap);
  }
  function renderNavigation(items) {
    // New API RC.53 public header and dashboard use direct-link groups. Find
    // semantic native routes rather than relying on a translated menu string.
    const header = [...document.querySelectorAll('header')].find(h=>h.querySelector('a[href="/"],a[href="/dashboard"],a[href="/dashboard/overview"],a[href="/pricing"]'));
    if(!header)return;
    const groups = [...header.querySelectorAll('nav,div')].filter(e=>directLinks(e).some(isNative)&&directLinks(e).length>=2);
    let target=groups.find(e=>e.matches('nav'))||groups.find(e=>e.classList.contains('lg:flex'))||groups[0]||header.querySelector('nav > div.hidden.min-w-0.lg\\:flex');
    if(target){const links=directLinks(target); const last=links.at(-1);place(target,'desktop',items,false,false,last?.nextElementSibling);}
    else if(header.classList.contains('sticky')){const nativeRow=header.firstElementChild;if(nativeRow)place(nativeRow,'desktop',items,false);}
    // Public mobile menu is the full-screen overlay's nav. Exclude sidebars.
    const mobile=[...document.querySelectorAll('nav')].filter(n=>!header.contains(n)&&n.closest('.lg\\:hidden.fixed')&&(directLinks(n).some(isNative)||n.classList.contains('flex-col')));
    for(const n of mobile)place(n,'mobile',items,true);
    // Dashboard's native top navigation is hidden on mobile; use a small
    // dropdown in the same header row. Public menu has its own mobile overlay.
    if(header.classList.contains('sticky')&&header.firstElementChild)place(header.firstElementChild,'compact',items,false,true);
  }
  function makeInput(value,placeholder,type='text') {const input=element('input');input.type=type;if(type==='checkbox')input.checked=!!value;else{input.value=value||'';input.placeholder=placeholder;}return input;}
  function label(text,input){const e=element('label',text);e.append(input);return e;}
  function makeButton(text,fn){const b=element('button',text);b.type='button';b.addEventListener('click',fn);return b;}
  // The New API settings shell is a height-constrained flex column. Its
  // header and scrolling body are siblings; appending to <main> steals space
  // from the original settings. Locate the native form *inside* that body
  // and append to the form's normal-flow parent, never inside the form.
  function settingsMount(title) {
    if(!title)return null;
    const main=title.closest('main');
    for(let frame=title.parentElement;main&&frame&&frame!==main;frame=frame.parentElement){
      for(const area of frame.children){
        if(area.contains(title)||!['auto','scroll'].includes(getComputedStyle(area).overflowY))continue;
        const forms=[...area.querySelectorAll('form')].filter(form=>form.querySelector('[role="switch"],[data-slot="switch"]'));
        if(forms.length!==1)continue;
        const form=forms[0], parent=form.parentElement;
        if(parent&&area.contains(parent)&&!parent.closest('form'))return parent;
      }
    }
    // Unknown versions fail closed instead of floating over native controls.
    return null;
  }
  function renderPanel() {
    const active=location.pathname.replace(/\/$/,'')===settingsPath&&config?.Enabled;
    if(!active){panel?.remove();panel=null;panelDirty=false;return;}
    // The native route is Root-protected. The API independently validates the
    // original native session and role; DOM visibility never grants authority.
    const title=[...document.querySelectorAll('main h1,main h2,main h3')].find(h=>/^(顶部导航|Header Navigation|Top Navigation)$/i.test((h.textContent||'').trim()));
    const holder=settingsMount(title);
    if(!holder){panel?.remove();panel=null;panelDirty=false;return;}
    if(panel?.isConnected && (panelDirty||panel.dataset.revision===String(config.Revision))){
      if(panel.parentElement!==holder||holder.lastElementChild!==panel)holder.append(panel);
      return;
    }
    panel?.remove();panel=element('section','','ts-nav-panel');panel.dataset.tsNavPanel='true';panel.dataset.revision=String(config.Revision);
    panel.append(element('h2','TokenShop · 自定义导航'),element('p','由 TokenShop 提供 · 配置与 TokenShop 插件管理同步，仅 Root 管理员可以保存。'));
    if(external)panel.append(element('p','保存时向已配置的 TokenShop 发送一次短期 New API 会话凭证以核验 Root 身份，不共享刷新 Cookie。'));
    const rows=element('div','','ts-nav-rows'), message=element('p','','ts-nav-message');message.setAttribute('role','status');
    let draft=config.Items.map(v=>({...v}));const revision=config.Revision;
    function draw(){rows.replaceChildren();draft.forEach((v,i)=>{const row=element('div','','ts-nav-row');
      const title=makeInput(v.Title,'菜单名称');title.maxLength=40;const url=makeInput(v.URL,'https://…','url');url.maxLength=2048;
      const enabled=makeInput(v.Enabled,'','checkbox'),newTab=makeInput(v.NewTab,'','checkbox'),login=makeInput(v.LoginOnly,'','checkbox');
      const sync=()=>{Object.assign(v,{Title:title.value,URL:url.value,Enabled:enabled.checked,NewTab:newTab.checked,LoginOnly:login.checked});panelDirty=true;};
      for(const field of [title,url,enabled,newTab,login])field.addEventListener('input',sync);
      row.append(label('名称',title),label('跳转地址',url));const options=element('div','','ts-nav-options');options.append(label('启用',enabled),label('新窗口',newTab),label('登录后显示',login));row.append(options);
      const actions=element('div','','ts-nav-actions');const up=makeButton('↑',()=>{[draft[i-1],draft[i]]=[draft[i],draft[i-1]];panelDirty=true;draw();});up.disabled=i===0;up.setAttribute('aria-label','上移');const down=makeButton('↓',()=>{[draft[i+1],draft[i]]=[draft[i],draft[i+1]];panelDirty=true;draw();});down.disabled=i===draft.length-1;down.setAttribute('aria-label','下移');actions.append(up,down,makeButton('移除',()=>{draft.splice(i,1);panelDirty=true;draw();}));row.append(actions);rows.append(row);});}
    const buttons=element('div','','ts-nav-actions');
    const save=makeButton('保存自定义导航',async()=>{save.disabled=true;message.textContent='正在验证管理员会话…';try{
      const request=async()=>{
        const body=JSON.stringify({Enabled:true,Items:draft,Revision:revision});
        if(!external)return fetch(writePath,{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body});
        // Explicit save only: native refresh stays on New API's origin. Send
        // only a fresh short-lived dashboard JWT to the configured TokenShop
        // server, never the HttpOnly refresh cookie or a persistent PAT.
        const auth=await fetch('/api/user/auth/refresh',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:'{}',redirect:'error'});
        const info=await auth.json();
        if(!auth.ok||!info.success||info.data?.user?.role!==100||info.data?.user?.status!==1||!info.data?.access_token)throw new Error('请重新登录 New API Root 管理员');
        return fetch(writePath,{method:'POST',credentials:'omit',redirect:'error',headers:{'Content-Type':'application/json','Authorization':'Bearer '+info.data.access_token},body});
      };
      // Match the native New API refresh lock; avoid racing its token rotation.
      const response=navigator.locks?await navigator.locks.request('new-api:auth-refresh',{mode:'exclusive'},request):await request();
      if(!response.ok)throw new Error((await response.text()).trim()||'保存失败');panelDirty=false;message.textContent='已保存';await refresh();
    }catch(error){message.textContent=error.message||'保存失败';}finally{save.disabled=false;}});
    buttons.append(makeButton('添加菜单',()=>{if(draft.length>=12){message.textContent='最多12项';return;}draft.push({Title:'',URL:'',Enabled:true,NewTab:false,LoginOnly:false});panelDirty=true;draw();}),save);
    panel.append(rows,buttons,message);draw();
    // Same scroll area, separate from the native form and after all its fields.
    holder.append(panel);
  }
  function render(){scheduled=false;if(external&&config?.Enabled&&!document.querySelector('link[data-ts-nav-css]')){const css=element('link');css.rel='stylesheet';css.href=base+'style.css';css.dataset.tsNavCss='1';css.referrerPolicy='no-referrer';document.head.append(css);}if(!config?.Enabled){if(external)document.querySelector('link[data-ts-nav-css]')?.remove();document.querySelectorAll('[data-ts-nav]').forEach(e=>e.remove());renderPanel();return;}renderNavigation(visibleItems());renderPanel();}
  function schedule(){if(!scheduled){scheduled=true;requestAnimationFrame(render);}}
  async function refresh(){try{const response=await fetch(base+'config',{cache:'no-store',credentials:external?'omit':'same-origin',redirect:'error'});if(!response.ok){if(external){config=null;schedule();}return;}const next=await response.json();if(!Array.isArray(next.Items)||typeof next.Enabled!=='boolean')return;config=next;schedule();}catch{if(external){config=null;schedule();}}}
  const start=()=>{new MutationObserver(schedule).observe(document.body,{childList:true,subtree:true});window.addEventListener('popstate',schedule);window.addEventListener('resize',schedule);refresh();setInterval(refresh,20000);};
  if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',start,{once:true});else start();
})();
