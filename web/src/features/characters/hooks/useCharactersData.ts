import { useCallback, useEffect, useState } from "react";
import type { QClient } from "@/client/api";
import type {
  Character,
  DecisionModelInfo,
  LLMRolesConfig,
  ModelInfo,
  Persona,
  ProviderSummary,
  ToolSummary,
} from "@/client/types";

export function useCharactersData(client: QClient) {
  const [characters, setCharacters] = useState<Character[]>([]);
  const [personas, setPersonas] = useState<Persona[]>([]);
  const [models, setModels] = useState<ModelInfo[]>([]);
  const [providers, setProviders] = useState<ProviderSummary[]>([]);
  const [defaultRoles, setDefaultRoles] = useState<LLMRolesConfig>({});
  const [decisionModels, setDecisionModels] = useState<DecisionModelInfo[]>([]);
  const [toolCatalog, setToolCatalog] = useState<ToolSummary[]>();
  const [toolCatalogFailed, setToolCatalogFailed] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let active = true;
    void Promise.all([
      client.listCharacters(),
      client.listPersonas(),
      client.listModels(),
      client.listDecisionModels(),
    ])
      .then(([cRes, pRes, mRes, dRes]) => {
        if (!active) return;
        setCharacters(cRes.items);
        setPersonas(pRes.items);
        setModels(mRes.models);
        setProviders(mRes.providers ?? []);
        setDefaultRoles(mRes.default_roles ?? {});
        setDecisionModels(dRes.models);
        setLoaded(true);
        setError("");
      })
      .catch((err) => {
        if (!active) return;
        setLoaded(true);
        setError(err instanceof Error ? err.message : "Failed to load catalog");
      });
    return () => {
      active = false;
    };
  }, [client]);

  useEffect(() => {
    let active = true;
    void client.listTools().then(
      ({ items }) => {
        if (active) {
          setToolCatalog(items);
          setToolCatalogFailed(false);
        }
      },
      () => {
        if (active) setToolCatalogFailed(true);
      },
    );
    return () => {
      active = false;
    };
  }, [client]);

  const refreshAll = useCallback(async () => {
    try {
      const [cRes, pRes, mRes, dRes] = await Promise.all([
        client.listCharacters(),
        client.listPersonas(),
        client.listModels(),
        client.listDecisionModels(),
      ]);
      setCharacters(cRes.items);
      setPersonas(pRes.items);
      setModels(mRes.models);
      setProviders(mRes.providers ?? []);
      setDefaultRoles(mRes.default_roles ?? {});
      setDecisionModels(dRes.models);
      setLoaded(true);
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load catalog");
    }
  }, [client]);

  return {
    characters,
    personas,
    models,
    providers,
    defaultRoles,
    decisionModels,
    toolCatalog,
    toolCatalogFailed,
    loaded,
    error,
    refreshAll,
    clearError: () => setError(""),
  };
}
