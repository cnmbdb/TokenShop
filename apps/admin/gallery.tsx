import { useState } from "react";
import {
  Button,
  Input,
  Textarea,
  Badge,
  Card,
  PageTitle,
  Switch,
  Panel,
  Empty,
  Skeleton,
  Separator,
} from "./components/ui";
export function Gallery() {
  const [enabled, set] = useState(true);
  return (
    <>
      <PageTitle
        title="组件库"
        description="预览后台通用组件。这里的操作仅用于体验界面。"
      />
      <div className="grid gap-5 lg:grid-cols-2">
        <Card className="p-5">
          <h2 className="font-semibold">按钮与弹层</h2>
          <div className="flex flex-wrap gap-2">
            <Panel title="对话框示例" trigger={<Button>打开对话框</Button>}>
              按 Esc 或点击外部区域关闭。
            </Panel>
            <Panel
              side="right"
              title="详情抽屉"
              trigger={<Button variant="outline">查看抽屉</Button>}
            >
              抽屉适合查看记录、差异与操作历史。
            </Panel>
            <Button disabled>不可用</Button>
          </div>
          <Separator />
          <div className="flex flex-wrap gap-2">
            <Badge tone="success">正常</Badge>
            <Badge tone="warning">待处理</Badge>
            <Badge tone="danger">异常</Badge>
            <Badge tone="info">核对中</Badge>
            <Badge>停用</Badge>
          </div>
        </Card>
        <Card className="p-5">
          <h2 className="font-semibold">表单控件</h2>
          <label className="flex justify-between">
            启用示例输入
            <Switch checked={enabled} onCheckedChange={set} />
          </label>
          <label>
            渠道名称
            <Input
              disabled={!enabled}
              className="mt-2"
              placeholder="输入渠道名称"
            />
          </label>
          <label>
            备注
            <Textarea
              className="mt-2"
              disabled={!enabled}
              placeholder="输入备注"
            />
          </label>
        </Card>
        <Card className="p-5">
          <h2 className="font-semibold">加载占位</h2>
          <Skeleton className="h-6 w-1/2" />
          <Skeleton className="h-4" />
          <Skeleton className="h-4 w-4/5" />
        </Card>
        <Card className="p-5">
          <h2 className="font-semibold">空状态</h2>
          <Empty>暂无记录</Empty>
        </Card>
      </div>
    </>
  );
}
