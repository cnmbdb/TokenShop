import {test} from 'node:test';
import assert from 'node:assert/strict';
import {engineProgress,saleBusy,saleEditable} from '../sale-progress.ts';
const fixture=(overrides={})=>({
 ID:1,Stage:'authorization',ResourceStatus:'pending',AccountBound:false,GroupReady:false,
 IdentityReady:false,KeyReady:false,Channel:0,Enabled:false,Phase:'idle',Issue:'',Health:'待检查',
 Ratio:1,Applied:0,Approved:false,Active:false,Listed:false,...overrides
});
const states=(p)=>p.steps.map(s=>s.state);
test('pending authorization never reports a channel or fake completed step',()=>{
 const v=fixture();
 const [sub,next]=engineProgress(v);
 assert.equal(sub.label,'等待授权');assert.deepEqual(states(sub),['waiting','waiting','waiting','waiting']);
 assert.deepEqual(states(next),['waiting','waiting','waiting','waiting']);
 assert.equal(saleEditable(v),false);
 assert.equal(engineProgress(v,true)[0].steps[0].state,'working');
});
test('only bind skips sale steps and supports later configuration',()=>{
 const v=fixture({Stage:'ready',ResourceStatus:'paused',AccountBound:true});
 const [sub,next]=engineProgress(v);
 assert.deepEqual(states(sub),['done','skipped','skipped','skipped']);
 assert.equal(next.label,'未开启托售');assert.deepEqual(states(next),['skipped','skipped','skipped','skipped']);
 assert.equal(saleEditable(v),true);
});
test('provisioning updates cards from stored stages; New API waits for key',()=>{
 let v=fixture({Stage:'identity',ResourceStatus:'checking',AccountBound:true,GroupReady:true,Enabled:true,Phase:'provisioning'});
 assert.equal(saleBusy(v),true);assert.equal(saleEditable(v),false);
 assert.deepEqual(states(engineProgress(v)[0]),['done','done','working','waiting']);
 assert.equal(engineProgress(v)[1].label,'等待 Sub2API');
 v={...v,Stage:'channel',IdentityReady:true,KeyReady:true};
 const [sub,next]=engineProgress(v);
 assert.equal(sub.label,'已完成');assert.equal(next.steps[0].state,'working');
});
test('channel created does not imply price, approval, or listing',()=>{
 const v=fixture({Stage:'ready',ResourceStatus:'paused',AccountBound:true,GroupReady:true,IdentityReady:true,KeyReady:true,Channel:7,Enabled:true,Phase:'queued'});
 const [,next]=engineProgress(v);
 assert.deepEqual(states(next),['done','working','waiting','waiting']);
 assert.equal(saleEditable(v),false);
});
test('synced pending approval and failed health cannot appear listed',()=>{
 let v=fixture({Stage:'ready',ResourceStatus:'active',AccountBound:true,GroupReady:true,IdentityReady:true,KeyReady:true,Channel:7,Enabled:true,Phase:'synced',Applied:1,Active:true});
 assert.equal(engineProgress(v)[1].label,'等待平台准入');
 v={...v,Approved:true,Health:'余额不足'};
 assert.equal(engineProgress(v)[1].steps[3].state,'blocked');
 assert.equal(saleBusy(v),false);
 v={...v,Health:'正常',Listed:true};
 assert.deepEqual(states(engineProgress(v)[1]),['done','done','done','done']);
 assert.equal(engineProgress(v)[1].label,'已上架');
});
test('review errors stop progress and prohibit another configuration',()=>{
 const v=fixture({Stage:'key',ResourceStatus:'checking',AccountBound:true,GroupReady:true,IdentityReady:true,Enabled:true,Phase:'review',Issue:'需要核对'});
 assert.equal(engineProgress(v)[0].steps[3].state,'blocked');
 assert.equal(saleEditable(v),false);assert.equal(saleBusy(v),false);
 assert.equal(engineProgress(v)[1].steps[0].state,'waiting');
});
