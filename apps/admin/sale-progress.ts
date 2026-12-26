// A progress indicator is derived from persisted evidence, not a timer.
// No upstream credentials or raw administrator responses are needed here.
export type SaleProgress = {
 ID:number; Stage:string; ResourceStatus:string; AccountBound:boolean;
 GroupReady:boolean; IdentityReady:boolean; KeyReady:boolean;
 Channel:number; Enabled:boolean; Phase:string; Issue:string; Health:string;
 Ratio:number; Applied:number; Approved:boolean; Active:boolean; Listed:boolean;
};
export type ProgressState = "done"|"working"|"waiting"|"blocked"|"skipped";
export type ProgressStep = {label:string; state:ProgressState};
export type EngineProgress = {steps:ProgressStep[]; label:string; tone:"neutral"|"info"|"success"|"danger"|"warning"};
export function saleBusy(v:SaleProgress) {
 return !v.Issue && (["queued","provisioning"].includes(v.Phase) ||
   (v.Enabled && v.Phase==="synced" && v.Approved && v.Active && !v.Listed &&
    ["","待检查","等待托售同步"].includes(v.Health)));
}
export function saleEditable(v:SaleProgress) {
 return v.Stage==="ready" && ["active","paused"].includes(v.ResourceStatus) &&
   !["provisioning","review","queued"].includes(v.Phase);
}
export function engineProgress(v:SaleProgress, submitting=false):[EngineProgress,EngineProgress] {
 const pending=v.ResourceStatus==="pending";
 const expired=v.ResourceStatus==="expired";
 const checking=v.ResourceStatus==="checking";
 const busy=saleBusy(v);
 const issue=!!v.Issue || ["error","review"].includes(v.Phase);
 const configuring=v.Enabled||v.Phase==="provisioning"||v.GroupReady||v.KeyReady||v.Channel>0;
 const step=(label:string,state:ProgressState):ProgressStep=>({label,state});
 const unfinished=(stage:string):ProgressState=>checking&&v.Stage===stage ? (issue?"blocked":busy||submitting?"working":"waiting"):"waiting";
 const account=step("账号授权与绑定",v.AccountBound?"done":expired?"blocked":pending?(submitting?"working":"waiting"):checking?(issue?"blocked":busy||submitting?"working":"waiting"):"waiting");
 const subSteps=[account,
   step("托售专属分组",v.GroupReady?"done":configuring?unfinished("group"):v.Stage==="ready"?"skipped":"waiting"),
   step("服务账号创建",v.IdentityReady?"done":configuring?unfinished("identity"):v.Stage==="ready"?"skipped":"waiting"),
   step("专属分组密钥",v.KeyReady?"done":configuring?unfinished("key"):v.Stage==="ready"?"skipped":"waiting")];
 // A group ID can predate the actual account update; do not claim that the
 // account has been assigned to the exclusive group until that stage advances.
 if(v.Stage==="account" && v.GroupReady) subSteps[1]=step("托售专属分组",issue?"blocked":busy||submitting?"working":"waiting");
 if(v.Stage==="pause"&&checking)subSteps[0]=step("账号授权与绑定",submitting?"working":"blocked");
 const channelDone=v.Channel>0;
 const priceDone=v.Applied>0&&v.Applied===v.Ratio&&v.Phase==="synced";
 const intended=v.Enabled;
 const healthDone=v.Health==="正常" && v.Active;
 const nativeSteps=[
   step("独立渠道创建",channelDone?"done":!intended&&v.Stage==="ready"?"skipped":issue&&v.Stage==="channel"?"blocked":checking&&v.Stage==="channel"&&(busy||submitting)?"working":"waiting"),
   step("托售定价同步",priceDone?"done":!intended&&v.Stage==="ready"?"skipped":issue&&channelDone?"blocked":channelDone&&busy?"working":"waiting"),
   step("平台准入",intended&&v.Approved?"done":!intended&&v.Stage==="ready"?"skipped":"waiting"),
   step("健康检查与上架",v.Listed?"done":!intended&&v.Stage==="ready"?"skipped":issue&&channelDone?"blocked":
      intended&&channelDone&&priceDone&&v.Approved&&v.Active?(healthDone||busy?"working":"blocked"):"waiting")
 ];
 const summarize=(steps:ProgressStep[],fallback:string):EngineProgress=>{
   if(steps.some(s=>s.state==="blocked"))return {steps,label:"需核对",tone:"danger"};
   if(steps.some(s=>s.state==="working"))return {steps,label:"处理中",tone:"info"};
   if(steps.every(s=>s.state==="done"))return {steps,label:"已完成",tone:"success"};
   return {steps,label:fallback,tone:"neutral"};
 };
 const sub=summarize(subSteps,pending?(submitting?"正在授权":"等待授权"):checking&&!busy&&!submitting?"等待确认":v.AccountBound&&!configuring?"已绑定 · 未托售":configuring&&busy?"等待配置":"等待接入");
 const native=summarize(nativeSteps,v.Listed?"已上架":!intended&&v.Stage==="ready"?"未开启托售":!v.KeyReady&&!channelDone?"等待 Sub2API":!v.Approved?"等待平台准入":!v.Active&&channelDone?"账号已暂停":"等待同步");
 if(v.Listed){native.label="已上架";native.tone="success";}
 if(!intended&&v.Stage==="ready"&&!issue){native.label="未开启托售";native.tone="neutral";}
 if(issue && (v.Stage==="channel"||channelDone)){native.label="需核对";native.tone="danger";}
 return [sub,native];
}
