import {test} from 'node:test';
import assert from 'node:assert/strict';
import {modelMappingPatch,toggleDiscoveredModel,addDiscoveredModels} from '../sub2-models.ts';

test('an unchanged selection is omitted from a remark-only save, including unrestricted accounts',()=>{
 const mapping={'a':'a','b':'upstream-b','c':'c'};
 assert.equal(modelMappingPatch(mapping,{...mapping}),undefined);
 assert.equal(modelMappingPatch(null,{}),undefined);
 assert.equal(modelMappingPatch({},{}),undefined);
});
test('only explicit selection or add-all changes a mapping; existing mapped targets remain',()=>{
 const original={'a':'a','b':'upstream-b','c':'c'};
 assert.strictEqual(toggleDiscoveredModel(original,'b',true),original);
 const explicit=toggleDiscoveredModel(original,'d',true);
 assert.deepEqual(modelMappingPatch(original,explicit),{...original,d:'d'});
 assert.deepEqual(addDiscoveredModels(original,['b','d','d']),explicit);
 assert.deepEqual(modelMappingPatch(original,{}),{});
 assert.deepEqual(modelMappingPatch(null,toggleDiscoveredModel({},'d',true)),{d:'d'});
 assert.deepEqual(original,{'a':'a','b':'upstream-b','c':'c'});
});
test('the selection limit is enforced for both checkbox and add-all',()=>{
 const original=Object.fromEntries(Array.from({length:149},(_,i)=>['m'+i,'m'+i]));
 const result=addDiscoveredModels(original,['new','extra']);
 assert.equal(Object.keys(result).length,150);
 assert.equal(result.new,'new');
 assert.strictEqual(toggleDiscoveredModel(result,'extra',true),result);
});
