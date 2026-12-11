import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { setGlassTempo } from "@/components/liquid-glass";
import App from "./App";
import "./index.css";

setGlassTempo("default");

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
