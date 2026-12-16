-- 000007_season_profiles.sql: 大赛季版本配置表（驱动前端标题、赛季专属机制、快捷提问与提示词变量热更新）
CREATE TABLE IF NOT EXISTS season_profiles (
    version          VARCHAR(32)  PRIMARY KEY,
    season_name      VARCHAR(64)  NOT NULL DEFAULT '',
    app_title        VARCHAR(128) NOT NULL,
    chat_title       VARCHAR(128) NOT NULL DEFAULT '',
    mechanic_label   VARCHAR(64)  NOT NULL DEFAULT '',
    mechanic_desc    TEXT         NOT NULL DEFAULT '',
    mechanic_options JSONB        NOT NULL DEFAULT '[]'::jsonb,
    mechanic_aliases JSONB        NOT NULL DEFAULT '{}'::jsonb,
    removed_augments JSONB        NOT NULL DEFAULT '[]'::jsonb,
    extra_rules      TEXT         NOT NULL DEFAULT '',
    quick_prompts    JSONB        NOT NULL DEFAULT '[]'::jsonb,
    is_active        BOOLEAN      NOT NULL DEFAULT FALSE,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- 保证任意时刻最多仅有一个处于激活状态的赛季版本
CREATE UNIQUE INDEX IF NOT EXISTS idx_season_profiles_single_active
    ON season_profiles (is_active)
    WHERE is_active = TRUE;

-- 幂等写入默认 4.0（音乐季）初始配置（仅当表内尚无任何激活赛季时置为激活）
INSERT INTO season_profiles (
    version,
    season_name,
    app_title,
    chat_title,
    mechanic_label,
    mechanic_desc,
    mechanic_options,
    mechanic_aliases,
    removed_augments,
    extra_rules,
    quick_prompts,
    is_active
)
VALUES (
    '4.0',
    '音乐季',
    '海克斯大乱斗 4.0 AI 攻略助手',
    '海克斯大乱斗 4.0 实战对话助手',
    '4.0 乐队机制',
    '八大音乐乐队全局机制',
    '[
      {"name":"K/DA","desc":"抢卡与高频刷新乐队"},
      {"name":"真实伤害","desc":"锻造器与属性成长乐队"},
      {"name":"五杀摇滚","desc":"单技能极效强化乐队"},
      {"name":"命令行","desc":"海克斯升阶与质变乐队"},
      {"name":"太空律动","desc":"开局经济与滚雪球乐队"},
      {"name":"心之钢","desc":"心之钢贴纸叠层乐队"},
      {"name":"咖啡甜心","desc":"血包续航与移速乐队"},
      {"name":"小蜜蜂","desc":"蜂蜜召唤与弹射乐队"}
    ]'::jsonb,
    '{
      "kda":"K/DA",
      "k/da":"K/DA",
      "五杀":"五杀摇滚",
      "真伤":"真实伤害",
      "蜜蜂":"小蜜蜂",
      "心之钢乐队":"心之钢"
    }'::jsonb,
    '["暴击飞弹","位面转移","空投熊","大招工具人"]'::jsonb,
    '',
    '[
      "当前最新版本 S 级胜率最高的前 5 名英雄是谁？",
      "卡莎拿到秘术冲拳后，海克斯联动和核心装备怎么出？",
      "厄加特拿到黄金海克斯「装甲冲击」怎么转纯护甲核弹流？",
      "当前版本有哪些已经移除的旧海克斯要注意避坑？"
    ]'::jsonb,
    NOT EXISTS (SELECT 1 FROM season_profiles WHERE is_active = TRUE)
)
ON CONFLICT (version) DO NOTHING;
