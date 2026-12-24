import React, { useState } from "react";
import {
  Plus,
  Ellipsis,
  Trash2,
  Download,
  RefreshCw,
  History,
} from "lucide-react";
import {
  useApp,
  Page,
  Panel,
  Empty,
  Button,
  SearchBox,
  Segments,
  Badge,
  Menu,
  Item,
  OS,
} from "../components/ui";

export function Images() {
  const { images, admin, actor, open, run, diskBlocked } = useApp();
  const [tab, setTab] = useState("All images"),
    [q, set] = useState("");
  const list = images.filter(
    (i) =>
      (tab === "All images" ||
        (tab === "Cached"
          ? i.cached
          : tab === "Catalog"
            ? i.source === "Catalog"
            : !!i.owner)) &&
      (i.name + " " + i.os).toLowerCase().includes(q.toLowerCase()),
  );
  return (
    <Page
      title="Images"
      subtitle="Download a base image or create a reusable VM template."
      actions={
        <Button
          disabled={diskBlocked}
          icon={Plus}
          variant="primary"
          onClick={() => open("add-image")}
        >
          Add image
        </Button>
      }
    >
      <div className="spread">
        <Segments
          values={["All images", "Cached", "Catalog", "Private"]}
          value={tab}
          onChange={setTab}
        />
        <SearchBox placeholder="Search images" value={q} set={set} />
      </div>
      <div className="image-grid">
        {list.map((i) => (
          <Panel key={i.id} className="image-card">
            <div className="spread">
              <span className="os large">
                <OS os={i.os} size={29} />
              </span>
              <Badge tone={i.cached ? "ok" : "muted"}>
                {i.cached ? "Cached" : "Not cached"}
              </Badge>
            </div>
            <h2>{i.name}</h2>
            <p>
              {i.version} · {i.size} · {i.owner ? "Private" : "Server-wide"}
            </p>
            <div className="spread">
              <span className="flex subtle">{i.source}</span>
              <Menu
                label={"Actions for " + i.name}
                trigger={<Ellipsis size={19} />}
              >
                <Item
                  icon={History}
                  onClick={() => open("history", { image: i })}
                >
                  Version history
                </Item>
                {i.cached && (admin || i.owner === actor.id) && (
                  <>
                    {i.source === "Catalog" && (
                      <Item
                        icon={RefreshCw}
                        disabled={diskBlocked}
                        onClick={() => run("update", { id: i.id })}
                      >
                        Update image
                      </Item>
                    )}
                    <Item
                      icon={Trash2}
                      danger
                      onClick={() =>
                        open("confirm", {
                          name: i.name,
                          id: i.id,
                          op: "remove-image",
                          catalog: i.source === "Catalog",
                        })
                      }
                    >
                      {i.source === "Catalog"
                        ? "Remove from cache"
                        : "Delete image"}
                    </Item>
                  </>
                )}
              </Menu>
            </div>
            {i.cached ? (
              <Button
                disabled={diskBlocked}
                icon={Plus}
                onClick={() => open("create", { image: i })}
              >
                Create VM
              </Button>
            ) : (
              <Button
                icon={Download}
                disabled={diskBlocked}
                onClick={() => run("cache", { id: i.id })}
              >
                Download
              </Button>
            )}
          </Panel>
        ))}
      </div>
      {!list.length && <Empty>No matching images</Empty>}
    </Page>
  );
}
