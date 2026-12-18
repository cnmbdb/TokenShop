import type { ComponentProps, ReactNode } from "react";
import { CircleAlert, Info, RefreshCw, Search, X } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "./alert";
import { Button } from "./button";
import { InputGroup, InputGroupAddon, InputGroupInput, InputGroupButton } from "./input-group";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./select";
import { Skeleton } from "./skeleton";
import { cn } from "../../utils";

export function Notice({ title, children, error = false, retry }: {
  title: string;
  children?: ReactNode;
  error?: boolean;
  retry?: () => void;
}) {
  return (
    <Alert
      role={error ? "alert" : "status"}
      variant={error ? "destructive" : "default"}
      className={cn("min-w-0 break-words", !error && "border-blue-500/20 bg-accent/50")}
    >
      {error ? <CircleAlert aria-hidden /> : <Info aria-hidden />}
      <AlertTitle>{title}</AlertTitle>
      {(children || retry) && (
        <AlertDescription className="flex flex-wrap items-center gap-3">
          {children && <span>{children}</span>}
          {retry && <Button type="button" size="sm" variant="outline" onClick={retry}><RefreshCw />重试</Button>}
        </AlertDescription>
      )}
    </Alert>
  );
}

export function LoadingRows({ label = "正在加载…" }: { label?: string }) {
  return (
    <div role="status" aria-busy="true" className="grid gap-3 rounded-lg border bg-card p-5">
      <span className="text-sm text-muted-foreground">{label}</span>
      {[1, 2, 3].map((row) => (
        <div key={row} aria-hidden className="grid grid-cols-[2fr_1fr_1fr] gap-3">
          <Skeleton className="h-7" /><Skeleton className="h-7" /><Skeleton className="h-7" />
        </div>
      ))}
    </div>
  );
}

export function SearchField({ className, onClear, ...props }: ComponentProps<typeof InputGroupInput> & {
  onClear: () => void;
}) {
  return (
    <InputGroup className={cn("w-full sm:max-w-xs", className)}>
      <InputGroupAddon><Search aria-hidden /></InputGroupAddon>
      <InputGroupInput type="search" {...props} />
      {props.value && (
        <InputGroupAddon align="inline-end">
          <InputGroupButton type="button" size="icon-xs" aria-label="清除搜索" onClick={onClear}><X /></InputGroupButton>
        </InputGroupAddon>
      )}
    </InputGroup>
  );
}

export function SelectField({ label, items, className, ...props }: ComponentProps<typeof Select> & {
  label: string;
  items: ReadonlyArray<{ value: string; label: string }>;
  className?: string;
}) {
  return (
    <Select {...props}>
      <SelectTrigger aria-label={label} className={className}><SelectValue placeholder={label} /></SelectTrigger>
      <SelectContent position="popper">
        {items.map((item) => <SelectItem key={item.value} value={item.value}>{item.label}</SelectItem>)}
      </SelectContent>
    </Select>
  );
}
