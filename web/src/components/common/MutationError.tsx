interface MutationLike {
  error: Error | null;
  submittedAt: number;
}

/** El fallo de la última acción lanzada, si falló. Las acciones sin
 *  formulario (interruptores, borrar, reordenar) no tienen otro sitio donde
 *  decirlo: sin esto el control vuelve atrás y parece que no se pulsó. */
export function MutationError({ of, className = "" }: { of: MutationLike[]; className?: string }) {
  const last = of.reduce((a, b) => (b.submittedAt > a.submittedAt ? b : a));
  if (!last.error) return null;
  return (
    <p role="alert" className={`text-xs text-error ${className}`}>
      {last.error.message}
    </p>
  );
}
