import React, { useState } from "react";
import { ChevronRight } from "lucide-react";
import { useApp, SearchBox, Empty } from "../components/ui";

export function SearchDialog() {
  const { vms, images, pages, close, open, diskBlocked } = useApp();
  const [q, set] = useState("");
  const results = [
    ...pages.map((p) => ({ name: p.title, to: p.id, type: "Page" })),
    ...vms.map((v) => ({
      name: v.name,
      to: "vm/" + v.id,
      type: "VM",
      ip: v.ip,
    })),
    ...(diskBlocked ? [] : images).map((i) => ({
      name: i.name,
      image: i,
      type: "Launch image",
    })),
  ].filter((o) =>
    (o.name + " " + (o.ip || "")).toLowerCase().includes(q.toLowerCase()),
  );
  function pick(r) {
    if (!r) return;
    if (r.image) open("create", { image: r.image });
    else {
      location.hash = r.to;
      close();
    }
  }
  return (
    <div className="fields">
      <SearchBox
        placeholder="Search pages, VMs and images"
        value={q}
        set={set}
        autoFocus
        onKeyDown={(e) => {
          if (e.key === "Enter") pick(results[0]);
        }}
      />
      <div className="results">
        {results.map((r, i) => (
          <button
            type="button"
            className="item"
            key={i}
            onClick={() => pick(r)}
          >
            {r.name}
            <small>{r.type}</small>
            <ChevronRight size={14} />
          </button>
        ))}
        {!results.length && <Empty>No results</Empty>}
      </div>
    </div>
  );
}
