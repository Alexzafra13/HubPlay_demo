/** El logo de HubPlay TV: el de HubPlay (mando y letra) con "TV". */
export function HubTVLogo({ height = 24, className }: { height?: number; className?: string }) {
  return (
    <img
      src="/hubplaytv_logo.svg"
      alt="HubPlay TV"
      style={{ height, width: "auto" }}
      className={className}
      draggable={false}
    />
  );
}
