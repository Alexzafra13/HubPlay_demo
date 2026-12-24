type Point = [x: number, y: number];

// Curva suave que pasa por todas las muestras sin salirse de ellas (cúbica
// monótona de Fritsch-Carlson): entre dos muestras nunca dibuja un pico propio.
export function smoothPath(points: Point[]): string {
  const slope = points.slice(1).map(([x, y], i) => (y - points[i][1]) / (x - points[i][0] || 1));
  const tangent = points.map((_, i) => {
    const before = slope[i - 1] ?? slope[i] ?? 0;
    const after = slope[i] ?? before;
    if (before * after <= 0) return 0;
    return (2 * before * after) / (before + after);
  });
  const n = (v: number) => v.toFixed(2);
  return points
    .map(([x, y], i) => {
      if (i === 0) return `M${n(x)},${n(y)}`;
      const [px, py] = points[i - 1];
      const third = (x - px) / 3;
      return `C${n(px + third)},${n(py + tangent[i - 1] * third)} ${n(x - third)},${n(y - tangent[i] * third)} ${n(x)},${n(y)}`;
    })
    .join("");
}
