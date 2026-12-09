// Extensiones aceptadas — espejo cliente-side del whitelist del backend.
// Aquí sólo gatea el file picker / drag-drop antes de iniciar tus, para
// que el usuario no espere a un 403 del servidor. La fuente de verdad
// es el backend (internal/upload/validator.go).
export const ACCEPTED_EXTENSIONS = [
  ".mkv", ".mp4", ".m4v", ".mov", ".avi", ".webm",
  ".ts", ".vob", ".mpg", ".mpeg",
  ".srt", ".ass", ".vtt",
];

// Set para lookups O(1) en validateFiles() que recorre cada fichero
// del drop. El array de arriba se conserva para el `accept=` del input
// (el atributo nativo necesita la lista comma-separated).
export const ACCEPTED_EXTENSIONS_SET = new Set(ACCEPTED_EXTENSIONS);
