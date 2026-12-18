import duckLogo from "../assets/tokenshop-telegram-duck.gif";
import duckLogoStill from "../assets/tokenshop-telegram-duck.webp";

export function BrandMark({ label }: { label?: string }) {
  return (
    <picture
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      className="grid size-8 shrink-0 place-items-center"
    >
      <source media="(prefers-reduced-motion: reduce)" srcSet={duckLogoStill} />
      <img src={duckLogo} alt="" width={28} height={28} className="size-7" />
    </picture>
  );
}
