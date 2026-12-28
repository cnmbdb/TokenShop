// Discovery is a read-only catalog operation. A model mapping patch is sent
// only after the member explicitly selects, removes, or edits a mapping.
export function modelMappingPatch(original:Record<string,string>|null,draft:Record<string,string>):Record<string,string>|undefined {
 const baseline=original??{};
 return Object.keys(draft).length===Object.keys(baseline).length&&Object.entries(draft).every(([key,value])=>Object.hasOwn(baseline,key)&&baseline[key]===value)?undefined:draft;
}
export function toggleDiscoveredModel(previous:Record<string,string>,model:string,checked:boolean):Record<string,string> {
 if (checked) {
  if (Object.hasOwn(previous,model)||Object.keys(previous).length>=150) return previous;
  return {...previous,[model]:model};
 }
 if (!Object.hasOwn(previous,model)) return previous;
 const next={...previous};delete next[model];return next;
}
export function addDiscoveredModels(previous:Record<string,string>,models:readonly string[]):Record<string,string> {
 return models.reduce((next,model)=>toggleDiscoveredModel(next,model,true),previous);
}
