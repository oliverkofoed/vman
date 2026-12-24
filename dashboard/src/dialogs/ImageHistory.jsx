import React from "react";
import { Badge } from "../components/ui";

export function ImageHistory({ image }) {
  return (
    <div className="fields">
      <h3>{image.name}</h3>
      {[image.version, ...(image.history || [])].map((v, i) => (
        <div className="spread" key={i}>
          {v}
          {i === 0 ? <Badge>Current</Badge> : <small>Previous</small>}
        </div>
      ))}
    </div>
  );
}
