<template>
  <div class="settings-card">
    <div class="settings-header">
      <h3>{{ lang.email_folders }}</h3>
      <p class="settings-desc">{{ lang.email_folders_desc }}</p>
    </div>

    <div class="tree-container">
      <el-tree
        :expand-on-click-node="false"
        :data="data"
        :defaultExpandAll="true"
        class="custom-tree"
      >
        <template #default="{ data }">
          <div class="tree-node-content">
            <div class="node-label">
              <el-icon class="folder-icon"><Folder /></el-icon>
              <span v-if="data.id !== -1">{{ data.label }}</span>
              <el-input
                v-if="data.id === -1"
                v-model="data.label"
                size="small"
                :placeholder="lang.folder_name"
                class="node-input"
                @blur="onInputBlur(data)"
                @keyup.enter="onInputBlur(data)"
                ref="newInput"
                autofocus
              ></el-input>
            </div>
            
            <div class="node-actions" v-if="isCustomGroup(data.id)">
              <el-button @click.stop="exportFolder(data)" size="small" type="info" text bg class="action-btn"
                         :aria-label="lang.export_folder" :title="lang.export_folder">
                <el-icon><Download /></el-icon>
              </el-button>
              <el-button @click.stop="add(data)" size="small" type="primary" text bg class="action-btn">
                <el-icon><Plus /></el-icon>
              </el-button>
              <el-button @click.stop="del(data)" size="small" type="danger" text bg class="action-btn">
                <el-icon><Delete /></el-icon>
              </el-button>
            </div>
          </div>
        </template>
      </el-tree>
    </div>

    <div class="form-actions">
      <el-button type="primary" @click="addRoot" class="add-root-btn" plain>
        <el-icon><Plus /></el-icon> {{ lang.add_group }}
      </el-button>
    </div>

    <el-divider class="settings-divider"/>

    <div class="settings-header">
      <h3>{{ lang.import_messages }}</h3>
      <p class="settings-desc">{{ lang.import_messages_desc }}</p>
    </div>
    <div class="settings-body import-row">
      <el-select v-model="importGroup" :placeholder="lang.folder" class="import-folder">
        <el-option v-for="folder in folderOptions" :key="folder.id" :label="folder.label" :value="folder.id"/>
      </el-select>
      <input ref="fileInput" type="file" accept=".eml,message/rfc822" multiple class="import-file"
             @change="importFiles"/>
      <el-button type="primary" plain :loading="importing" @click="pickFiles">{{ lang.choose_files }}</el-button>
    </div>
  </div>
</template>

<script setup>
import { reactive, ref, computed } from "vue";
import lang from "../i18n/i18n";
import { http } from "@/utils/axios";
import { ElMessage } from "element-plus";
import { Folder, Delete, Plus, Download } from "@element-plus/icons-vue";

const data = reactive([]);
const defaultGroupIds = new Set([2000000000, 2000000001, 2000000002, 2000000003, 2000000004]);

// Export streams what the folder holds as mbox; the browser downloads it
// directly because the response is the archive, not JSON.
const exportFolder = (group) => {
  window.location.href = "/api/email/export?group_id=" + encodeURIComponent(group.id);
};

const flatFolders = (items, out) => {
  for (const item of items) {
    if (typeof item.id === "number" && item.id >= 0) {
      out.push({ id: item.id, label: item.label });
    }
    if (Array.isArray(item.children)) flatFolders(item.children, out);
  }
  return out;
};
const folderOptions = computed(() => flatFolders(data, []));
const importGroup = ref(0);
const importing = ref(false);
const fileInput = ref(null);

const pickFiles = () => fileInput.value && fileInput.value.click();

// One request per file: an .eml is a whole message, so a partial failure only
// costs that file and the report says which ones failed.
const importFiles = async (event) => {
  const files = Array.from(event.target.files || []);
  if (files.length === 0) return;
  importing.value = true;
  let imported = 0;
  const failed = [];
  for (const file of files) {
    const body = new FormData();
    body.append("file", file);
    try {
      const res = await http.post("/api/email/import?group_id=" + encodeURIComponent(importGroup.value || 0), body);
      if (res.errorNo === 0) {
        imported += 1;
      } else {
        failed.push(file.name);
      }
    } catch {
      failed.push(file.name);
    }
  }
  importing.value = false;
  event.target.value = "";
  if (imported > 0) {
    ElMessage.success(lang.import_done.replace("{count}", String(imported)));
  }
  if (failed.length > 0) {
    ElMessage.error(lang.import_failed.replace("{names}", failed.join(", ")));
  }
};

const isCustomGroup = (id) => typeof id === 'number' && id > 0 && !defaultGroupIds.has(id);

const reload = () => {
  http.get("/api/group").then((res) => {
    if (res.errorNo !== 0 || !Array.isArray(res.data)) return;
    data.splice(0, data.length);
    data.push(...res.data);
  });
};

http.get("/api/group").then((res) => {
  if (res.errorNo === 0 && Array.isArray(res.data)) data.push(...res.data);
});

const removeNode = (items, target) => {
  const index = items.indexOf(target);
  if (index >= 0) {
    items.splice(index, 1);
    return true;
  }
  return items.some((item) => Array.isArray(item.children) && removeNode(item.children, target));
};

const del = function (dataObj) {
  if (dataObj.id === -1) {
    removeNode(data, dataObj);
    return;
  }
  if (!isCustomGroup(dataObj.id)) return;
  http.post("/api/group/del", { id: dataObj.id }).then((res) => {
    if (res.errorNo !== 0) {
      ElMessage({ message: res.errorMsg, type: "error" });
    } else {
      reload();
    }
  });
};

const add = function (item) {
  if (item.children == null) {
    item.children = [];
  }
  item.children.push({
    children: [],
    label: "",
    id: -1,
    parent_id: item.id,
  });
};

const addRoot = function () {
  data.push({
    children: [],
    label: "",
    id: -1,
    parent_id: 0,
  });
};

const onInputBlur = function (item) {
  if (item.label !== "") {
    http.post("/api/group/add", { name: item.label, parent_id: item.parent_id })
      .then((res) => {
        if (res.errorNo !== 0) {
          ElMessage({ message: res.errorMsg, type: "error" });
        } else {
          http.get("/api/group").then((res) => {
            data.splice(0, data.length);
            data.push(...res.data);
          });
        }
      });
  }
};
</script>

<style scoped>
.settings-card {
  padding: 0;
}

.settings-header {
  margin-bottom: 24px;
}

.settings-header h3 {
  font-size: 18px;
  font-weight: 600;
  color: var(--pm-text-primary);
  margin: 0 0 8px 0;
}

.settings-desc {
  font-size: 14px;
  color: var(--pm-text-secondary);
  margin: 0;
}

.tree-container {
  background: var(--pm-bg-secondary);
  border: 1px solid var(--pm-border-color);
  border-radius: var(--pm-radius-sm);
  padding: 16px;
  margin-bottom: 24px;
}

.custom-tree {
  background: transparent;
}

.tree-node-content {
  display: flex;
  justify-content: space-between;
  align-items: center;
  width: 100%;
  padding-right: 16px;
}

.node-label {
  display: flex;
  align-items: center;
  font-size: 14px;
  color: var(--pm-text-primary);
}

.folder-icon {
  margin-right: 8px;
  color: var(--pm-primary-color);
  font-size: 16px;
}

.node-input {
  width: 200px;
  margin-left: 8px;
}

.node-actions {
  display: flex;
  gap: 4px;
  opacity: 0;
  transition: opacity 0.2s;
}

.tree-node-content:hover .node-actions {
  opacity: 1;
}

.action-btn {
  padding: 4px 8px;
  height: 24px;
}

.form-actions {
  display: flex;
  justify-content: flex-start;
}

.import-row {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.import-folder {
  max-width: 240px;
}

.import-file {
  display: none;
}

.add-root-btn {
  border-radius: var(--pm-radius-sm);
}

/* Override element-plus tree hover styles */
:deep(.el-tree-node__content) {
  height: 40px;
  border-radius: var(--pm-radius-sm);
  margin-bottom: 4px;
}

:deep(.el-tree-node__content:hover) {
  background-color: var(--pm-bg-hover);
}
</style>
