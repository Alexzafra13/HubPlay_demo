// Cristal líquido con los valores de HubPlay. Va como primer hijo de un
// elemento con `data-glass-host`. El repintado al cambiar el fondo está en
// `glassRefresh`.
import { GlassLayer, type GlassLayerProps } from "./glass-layer";
import { installGlassRefresh } from "./glassRefresh";

export function HubGlass(props: GlassLayerProps) {
  installGlassRefresh();
  return <GlassLayer pull={false} {...props} />;
}
