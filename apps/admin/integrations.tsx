import {useMutation} from '@tanstack/react-query'
import {api} from './identity'
import {Button,Card,PageTitle,Badge} from './components/ui'
function Connection({sub=false}:{sub?:boolean}){
 const test=useMutation({mutationFn:()=>api<{status:string;ms:number}>('integrations/'+(sub?'sub2api':'new-api'),{})})
 return <Card className="p-6">
 <h2 className="text-lg font-semibold">{sub?'Sub2API':'New API'}</h2>
 <p>{sub?'读取分组列表，优先使用管理密钥，未设置时使用临时 JWT。':'读取渠道列表首页，验证管理员 ID 和访问令牌。'}</p>
 <div className="grid gap-1 text-muted-foreground">服务端环境变量
 {(sub?['SUB2API_URL','SUB2API_ADMIN_API_KEY','SUB2API_ADMIN_JWT']:['NEW_API_URL','NEW_API_USER_ID','NEW_API_ACCESS_TOKEN']).map(key=><code className="text-xs" key={key}>{key}</code>)}</div>
 <div className="mt-auto flex flex-wrap items-center justify-between gap-3"><span aria-live="polite">{test.isPending?'测试中…':test.error?test.error.message:test.data?<><Badge tone={test.data.status==='已连接'?'success':'warning'}>{test.data.status}</Badge> {test.data.ms} ms</>:'尚未测试'}</span>
 <Button disabled={test.isPending} onClick={()=>test.mutate()}>测试连接</Button></div></Card>
}
export function Integrations(){return <><PageTitle title="系统集成" description="仅检查管理接口的读取权限，不创建渠道、不调用模型。"/><div className="grid gap-5 lg:grid-cols-2"><Connection sub/><Connection/></div></>}
