import { Empty as EmptyLayout, EmptyHeader, EmptyMedia, EmptyTitle, EmptyDescription, EmptyContent } from "./empty";
import { Dialog, Switch as Toggle } from "radix-ui";
import { X, Inbox } from "lucide-react";
import { Button } from "./button";
import { cn } from "../../utils";
import type { ReactNode, ComponentProps } from "react";

export const tones = {
  neutral: "bg-muted text-muted-foreground",
  info: "bg-accent text-accent-foreground",
  success: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
  danger: "bg-rose-500/10 text-rose-700 dark:text-rose-300",
  warning: "bg-amber-500/10 text-amber-800 dark:text-amber-300",
};
export function Badge({
  tone = "neutral",
  children,
}: {
  tone?: keyof typeof tones;
  children: ReactNode;
}) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium whitespace-nowrap",
        tones[tone],
      )}
    >
      <span className="size-1.5 rounded-full bg-current" />
      {children}
    </span>
  );
}
export function Switch({
  className,
  ...props
}: ComponentProps<typeof Toggle.Root>) {
  return (
    <Toggle.Root
      className={cn(
        "inline-flex h-6 w-11 shrink-0 items-center rounded-full bg-zinc-400 p-0.5 transition-colors data-[state=checked]:bg-emerald-600 disabled:opacity-50",
        className,
      )}
      {...props}
    >
      <Toggle.Thumb className="size-5 rounded-full bg-white shadow transition-transform data-[state=checked]:translate-x-5" />
    </Toggle.Root>
  );
}
export function Panel({
  title,
  trigger,
  children,
  side,
  open,
  onOpenChange,
  className,
  scrollContent,
}: {
  title: string;
  trigger: ReactNode;
  children: ReactNode;
  side?: "left" | "right";
  open?: boolean;
  onOpenChange?: (v: boolean) => void;
  className?: string;
  scrollContent?: boolean;
}) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      {trigger && <Dialog.Trigger asChild>{trigger}</Dialog.Trigger>}
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-black/40" />
        <Dialog.Content
          aria-describedby={undefined}
          className={cn(
            "fixed z-50 overflow-y-auto bg-card text-foreground shadow-xl",
            side
              ? "inset-y-0"
              : "left-1/2 top-1/2 max-h-[90dvh] w-[min(92vw,440px)] -translate-x-1/2 -translate-y-1/2 rounded-xl",
            side === "left"
              ? "left-0 w-[min(86vw,280px)]"
              : side === "right"
                ? "right-0 w-[min(95vw,520px)]"
                : "",
            className,
          )}
        >
          <div className="flex items-center justify-between border-b p-4">
            <Dialog.Title className="text-base font-semibold">
              {title}
            </Dialog.Title>
            <Dialog.Close asChild>
              <Button variant="ghost" size="icon-sm" aria-label="关闭">
                <X />
              </Button>
            </Dialog.Close>
          </div>
          <div className={cn("p-5", scrollContent && "flex min-h-0 flex-1 flex-col overflow-y-auto pb-24")}>{children}</div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
export function Empty({ children, description, action }: {
  children: ReactNode;
  description?: string;
  action?: ReactNode;
}) {
  return (
    <EmptyLayout role="status" className="border-border/80 px-4 py-7 sm:p-8">
      <EmptyHeader>
        <EmptyMedia variant="icon"><Inbox aria-hidden /></EmptyMedia>
        <EmptyTitle className="text-base">{children}</EmptyTitle>
        {description && <EmptyDescription>{description}</EmptyDescription>}
      </EmptyHeader>
      {action && <EmptyContent>{action}</EmptyContent>}
    </EmptyLayout>
  );
}
export function PageTitle({
  title,
  description,
  action,
}: {
  title: string;
  description: string;
  action?: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 className="text-2xl font-bold tracking-tight">{title}</h1>
        <p className="mt-2 text-muted-foreground">{description}</p>
      </div>
      {action}
    </div>
  );
}
