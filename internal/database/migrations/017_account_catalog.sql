-- Display facts for the current managed approval only. Historical
-- execution continues to use its own frozen facts and original quote.
CREATE TABLE catalog_head (
 singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
 generation bigint NOT NULL UNIQUE CHECK(generation>0),
 site text NOT NULL,
 fingerprint text NOT NULL,
 valid_until timestamptz
);
CREATE TABLE catalog_targets (
 generation bigint NOT NULL REFERENCES catalog_head(generation) ON DELETE CASCADE,
 target text NOT NULL,
 connector text NOT NULL,
 model text NOT NULL,
 public_name text NOT NULL,
 protocol text NOT NULL,
 label text NOT NULL,
 unit text NOT NULL CHECK(unit IN ('tokens','call')),
 cache_write boolean NOT NULL,
 PRIMARY KEY(generation,target)
);
CREATE TABLE catalog_templates (
 generation bigint NOT NULL REFERENCES catalog_head(generation) ON DELETE CASCADE,
 template text NOT NULL,
 targets text[] NOT NULL CHECK(cardinality(targets) BETWEEN 1 AND 256),
 PRIMARY KEY(generation,template)
);

-- No addresses, connector names, target IDs, supplier prices or customer
-- material cross this interface. An unmapped suspension fails closed.
CREATE VIEW account_catalog_v1 AS
 SELECT DISTINCT h.site,r.revision,h.generation,h.valid_until,k.template,
   t.model,t.public_name,t.protocol,t.label,t.unit,t.cache_write
 FROM active_release a JOIN releases r ON a.revision=r.revision
 JOIN catalog_head h ON (h.site,h.fingerprint,h.generation)=(r.site,r.fingerprint,r.generation)
 JOIN catalog_templates k ON k.generation=h.generation
 JOIN catalog_targets t ON t.generation=h.generation AND t.target=ANY(k.targets)
 WHERE (h.valid_until IS NULL OR h.valid_until>statement_timestamp())
   AND r.bindings ? k.template AND t.label<>''
   AND EXISTS(SELECT FROM account_contract WHERE authority='postgres-v1')
   AND NOT EXISTS(
    SELECT FROM suspended_targets s LEFT JOIN catalog_targets other
      ON (other.generation,other.target)=(s.generation,s.target)
    WHERE s.generation=h.generation AND (other.target IS NULL OR other.connector=t.connector)
   );
