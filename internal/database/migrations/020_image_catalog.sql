-- Earlier image approvals remain private. Only a new full publication
-- can install one explicit listing per internal model and generation.
CREATE TABLE catalog_images (
 generation bigint NOT NULL REFERENCES catalog_head(generation) ON DELETE CASCADE,
 model text NOT NULL,
 label text NOT NULL CHECK(label ~ '^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$'),
 width bigint NOT NULL CHECK(width BETWEEN 1 AND 2048),
 height bigint NOT NULL CHECK(height BETWEEN 1 AND 2048),
 source_required boolean NOT NULL,
 scope_sha256 text NOT NULL CHECK(scope_sha256 ~ '^[0-9a-f]{64}$'),
 PRIMARY KEY(generation,model)
);

-- One release, template, expiry and suspension filter for both views.
-- Keep this intermediate view private to the owner of the catalog.
CREATE VIEW eligible_catalog_models AS
 SELECT DISTINCT h.site,r.revision,h.generation,h.valid_until,k.template,
   t.model,t.public_name,t.protocol,t.label,t.unit,t.cache_write
 FROM active_release a JOIN releases r ON a.revision=r.revision
 JOIN catalog_head h ON (h.site,h.fingerprint,h.generation)=(r.site,r.fingerprint,r.generation)
 JOIN catalog_templates k ON k.generation=h.generation
 JOIN catalog_targets t ON t.generation=h.generation AND t.target=ANY(k.targets)
 WHERE (h.valid_until IS NULL OR h.valid_until>statement_timestamp())
   AND r.bindings ? k.template
   AND EXISTS(SELECT FROM account_contract WHERE authority='postgres-v1')
   AND NOT EXISTS(
    SELECT FROM suspended_targets s LEFT JOIN catalog_targets other
      ON (other.generation,other.target)=(s.generation,s.target)
    WHERE s.generation=h.generation AND (other.target IS NULL OR other.connector=t.connector)
   );

CREATE OR REPLACE VIEW account_catalog_v1 AS
 SELECT site,revision,generation,valid_until,template,model,public_name,protocol,label,unit,cache_write
 FROM eligible_catalog_models
 WHERE label<>'' AND unit IN ('tokens','call');

CREATE VIEW account_image_catalog_v1 AS
 SELECT v.site,v.revision,v.generation,v.valid_until,v.template,
   v.model,v.public_name,v.protocol,p.label,p.width,p.height,p.source_required,p.scope_sha256
 FROM eligible_catalog_models v JOIN catalog_images p USING(generation,model)
 WHERE v.unit='image' AND v.label='' AND v.valid_until IS NOT NULL;
