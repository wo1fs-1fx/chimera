// What the drawing board needs of Excalidraw (plan-board/board.js).
import React from "react";
import { flushSync } from "react-dom";
import { createRoot } from "react-dom/client";
import { Excalidraw, convertToExcalidrawElements, restoreElements, CaptureUpdateAction } from "@excalidraw/excalidraw";
window.ExcalidrawBoard = { React, createRoot, flushSync, Excalidraw, convertToExcalidrawElements, restoreElements, CaptureUpdateAction };
