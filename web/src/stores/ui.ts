import { defineStore } from 'pinia'
import { ref } from 'vue'
import type { ID } from '@/api'

/** Transient UI state shared across the shell. */
export const useUi = defineStore('ui', () => {
  const paletteOpen = ref(false)
  const shortcutsOpen = ref(false)
  const scanSheetOpen = ref(false)
  /** Folder the user is currently looking at; uploads and "New folder" target it. */
  const currentFolderId = ref<ID | null>(null)
  const newFolderRequest = ref<{ parentId: ID | null } | null>(null)
  const filePickerRequest = ref(0)
  const cameraRequest = ref(0)
  const searchFocusRequest = ref(0)
  /** Opens the network scanner dialog. */
  const networkScanOpen = ref(false)
  /** Opens the bulk "location and paper status" dialog for these documents. */
  const placeRequest = ref<{ ids: ID[]; onDone?: () => void } | null>(null)

  function requestNewFolder(parentId: ID | null = currentFolderId.value) {
    newFolderRequest.value = { parentId }
  }

  function openFilePicker() {
    filePickerRequest.value++
  }

  function openCamera() {
    cameraRequest.value++
  }

  function focusSearch() {
    searchFocusRequest.value++
  }

  return {
    paletteOpen,
    shortcutsOpen,
    scanSheetOpen,
    currentFolderId,
    newFolderRequest,
    filePickerRequest,
    cameraRequest,
    searchFocusRequest,
    networkScanOpen,
    placeRequest,
    requestNewFolder,
    openFilePicker,
    openCamera,
    focusSearch,
  }
})
