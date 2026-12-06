import { Check } from 'lucide-react'

export default function WorkflowStepper({ steps, activeIndex, onSelectStep }) {
  return (
    <nav aria-label="Workflow steps" className="flex flex-wrap items-center gap-2 border-b border-[#262b36] bg-[#12151c] px-4 py-3">
      {steps.map((step, idx) => {
        const isCompleted = idx < activeIndex
        const isActive = idx === activeIndex
        const canClick = idx < activeIndex && typeof onSelectStep === 'function'

        return (
          <div key={step} className="flex items-center gap-2">
            <button
              type="button"
              disabled={!canClick}
              onClick={() => canClick && onSelectStep(idx)}
              className={`flex items-center gap-2 rounded-md px-2.5 py-1 text-xs font-medium transition-colors ${
                isActive
                  ? 'bg-blue-600 text-white'
                  : isCompleted
                    ? 'bg-[#1b2130] text-emerald-400 hover:bg-[#232b3d] cursor-pointer'
                    : 'bg-[#161922] text-slate-500 cursor-default'
              }`}
            >
              <span
                className={`flex h-4 w-4 items-center justify-center rounded-full text-[10px] font-semibold ${
                  isActive
                    ? 'bg-white/20 text-white'
                    : isCompleted
                      ? 'bg-emerald-500/20 text-emerald-400'
                      : 'bg-slate-800 text-slate-500'
                }`}
              >
                {isCompleted ? <Check className="h-3 w-3" /> : idx + 1}
              </span>
              <span>{step}</span>
            </button>
            {idx < steps.length - 1 && <span className="text-xs text-slate-600">→</span>}
          </div>
        )
      })}
    </nav>
  )
}
