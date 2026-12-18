-- Only advance an unchanged, shipped Small profile and its matching model
-- projections. Connections, edited routes and accepted run snapshots stay put.
WITH eligible AS (
 SELECT p.id, p.workspace_id, p."primary"->'model'->>'model' AS old_model
 FROM ai_profiles p
 JOIN ai_connections c ON c.workspace_id=p.workspace_id AND p."primary"->>'connection_id'=c.id::text
 WHERE p.id=md5('helpin-standard-ai-profile|'||p.workspace_id::text||'|small')::uuid
   AND p.name='Small' AND p.scope='workspace' AND p.user_id IS NULL
   AND p.deleted_at IS NULL AND p.fallback IS NULL AND p.agent_grant_id IS NULL
   AND p.revision IN (1,2,3)
   AND c.provider='openrouter' AND c.scope='workspace' AND c.user_id IS NULL AND c.superseded_by IS NULL
   AND p."primary"=jsonb_build_object(
     'connection_id',c.id,
     'model',jsonb_build_object('provider','openrouter','model',p."primary"->'model'->>'model',
       'controls','{"openrouter":{"provider":{"quantizations":["fp8","fp16","bf16","fp32"]}}}'::jsonb))
   AND (
     (p."primary"->'model'->>'model'='deepseek/deepseek-v4.1-flash-1017:nitro'
      AND (c.id=md5('helpin-standard-ai-connection|'||p.workspace_id::text||'|openrouter')::uuid
           OR (p.revision=1 AND c.funding='managed')))
     -- Connection consolidation preceded the 1017 refresh, which matched
     -- only the original generated connection ID.
     OR (p."primary"->'model'->>'model'='deepseek/deepseek-v4.1-flash:nitro'
         AND c.funding='managed' AND EXISTS (
           SELECT 1 FROM ai_connections original
           WHERE original.id=md5('helpin-standard-ai-connection|'||p.workspace_id::text||'|openrouter')::uuid
             AND original.workspace_id=p.workspace_id AND original.superseded_by=c.id))
   )
), upgraded AS (
 UPDATE ai_profiles p
 SET "primary"=jsonb_set(p."primary",'{model,model}','"deepseek/deepseek-v4.1-flash-1214:nitro"'),
     -- Provisioning keeps revision one eligible for automatic provider changes.
     revision=CASE WHEN p.revision=1 THEN 1 ELSE p.revision+1 END, updated_at=now()
 FROM eligible e WHERE p.id=e.id
 RETURNING p.id,p.workspace_id,e.old_model
), updated_agents AS (
 UPDATE agents a SET model='deepseek/deepseek-v4.1-flash-1214:nitro'
 FROM upgraded p WHERE a.ai_profile_id=p.id AND a.workspace_id=p.workspace_id
   AND a.provider='openrouter' AND a.model=p.old_model
 RETURNING a.id
)
UPDATE agent_versions v SET model='deepseek/deepseek-v4.1-flash-1214:nitro'
FROM upgraded p WHERE v.ai_profile_id=p.id AND v.workspace_id=p.workspace_id
 AND v.provider='openrouter' AND v.model=p.old_model;
