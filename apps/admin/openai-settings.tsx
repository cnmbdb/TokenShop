import {Label} from "./components/ui";

export const defaults = {Video:"inherit", Fingerprint:"off", Compact:"auto", Sizes:["1K","2K","4K"]};
export type OpenAISettings = typeof defaults;

export function OpenAIOptions({value,change,oauth}:{
  value:OpenAISettings; change:(v:OpenAISettings)=>void; oauth:boolean;
}){
  function choice(field:"Video"|"Fingerprint"|"Compact",title:string,hint:string,choices:Record<string,string>){
    return <label className="grid items-center gap-3 border-t pt-4 sm:grid-cols-[1fr_13rem]">
      <span className="text-sm font-medium">{title}<span className="mt-1 block text-xs font-normal leading-5 text-muted-foreground">{hint}</span></span>
      <select className="h-10 rounded-lg border border-input bg-background px-3 text-sm" value={value[field]}
        onChange={e=>change({...value,[field]:e.target.value})}>
        {Object.entries(choices).map(([id,label])=><option key={id} value={id}>{label}</option>)}
      </select>
    </label>
  }
  return <>
    {oauth&&choice("Video","Codex 视频读取桥接（video_read）","仅适用于直连的 OpenAI OAuth 账号。账号设置优先于渠道和全局配置。",{inherit:"跟随渠道 / 全局",enabled:"开启",disabled:"关闭"})}
    {oauth&&choice("Fingerprint","Codex 指纹收敛","默认透传客户端标识，可按设备或会话统一标识。",{off:"关闭（透传，默认）",device:"设备",session:"会话",full:"设备和会话"})}
    {choice("Compact","Compact 模式","控制本账号是否参与 /responses/compact 调度，自动模式跟随探测结果。",{auto:"自动",force_on:"强制开启",force_off:"强制关闭"})}
    <fieldset className="grid gap-2 border-t pt-4">
      <Label asChild><legend>生图尺寸档位</legend></Label>
      <div className="grid grid-cols-3 gap-2">{defaults.Sizes.map(size=>{
        const checked=value.Sizes.includes(size);
        return <label key={size} className="flex items-center gap-2 rounded-lg border p-2 text-sm">
          <input type="checkbox" checked={checked} disabled={checked&&value.Sizes.length===1}
            onChange={()=>change({...value,Sizes:checked?value.Sizes.filter(v=>v!==size):[...value.Sizes,size]})}/>{size}
        </label>
      })}</div>
      <p className="text-xs text-muted-foreground">至少选择一档。全选表示不限制 Images 和 Responses 生图尺寸。</p>
    </fieldset>
  </>
}
