/** El logo de HubPlay TV: el de HubPlay (mando y letra) con "TV".
 *  El alto lo pone quien lo usa (clase h-…). */
export function HubTVLogo({ className }: { className: string }) {
  return (
    <img
      src="/hubplaytv_logo.svg"
      alt="HubPlay TV"
      className={`w-auto ${className}`}
      draggable={false}
    />
  );
}
